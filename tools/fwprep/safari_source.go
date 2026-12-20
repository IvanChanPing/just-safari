// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/sha256"
	"encoding/base64"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"time"

	"golang.org/x/sync/singleflight"
)

// Only the confirmed Safari setup uses this reader. Do not
// follow redirects or accept an entire archive if the CDN ignores a Range.
// Run 50619515767 transferred 3,896,979,774 bytes. Include retry reservations.
const safariAttemptLimit = 3_900_000_000
const safariURL = "https://updates.cdn-apple.com/2026FallFCS/c88fcdd7-5c0b-4f57-81f3-42fc081327fc/iPhone14,7_27.2.1_24B156_Restore.ipsw"
const safariETag = "\"c3eb19e9c0b1b42876c5d5812f923fdf-1363\""

type safariSource struct {
	dir                          string
	client                       *http.Client
	pending                      singleflight.Group
	reserved, received, requests atomic.Int64
}

// Use the existing verified ZIP member parser. Only the pinned phone build is
// eligible. The caller owns a private cache, separate from the new root.
func openSafariSource(dir string, fw firmwareSet) (*localIPSW, *safariSource, error) {
	s := &safariSource{dir: filepath.Join(dir, "ranges-24B156"), client: &http.Client{
		Timeout:       90 * time.Second,
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}
	if err := os.MkdirAll(s.dir, 0700); err != nil {
		return nil, s, err
	}
	z, err := parseLocalIPSW(s, fw.ipswSize, fw.members())
	return z, s, err
}

// ReadAt receives AEA's exact encrypted segment or metadata request. Concurrent
// duplicate reads share one transfer. Never acknowledge a short response.
func (s *safariSource) ReadAt(buf []byte, off int64) (int, error) {
	if len(buf) == 0 {
		return 0, nil
	}
	if off < 0 || off >= ipswSize {
		return 0, io.EOF
	}
	n := min(int64(len(buf)), ipswSize-off)
	name := fmt.Sprintf("%d-%d", off, n)
	result, err, _ := s.pending.Do(name, func() (any, error) {
		path := filepath.Join(s.dir, name)
		if data, err := os.ReadFile(path); err == nil {
			if int64(len(data)) != n+sha256.Size {
				return nil, fmt.Errorf("bad cached length %s", name)
			}
			sum := sha256.Sum256(data[sha256.Size:])
			if string(sum[:]) != string(data[:sha256.Size]) {
				return nil, fmt.Errorf("bad cached checksum %s", name)
			}
			return data[sha256.Size:], nil
		} else if !os.IsNotExist(err) {
			return nil, err
		}
		var last error
		for attempt := 0; attempt < 3; attempt++ {
			if s.reserved.Add(n) > safariAttemptLimit {
				return nil, fmt.Errorf("3.90 GB range limit reached. Retry to reuse saved ranges")
			}
			data, err := s.fetch(off, n)
			if err != nil {
				last = err
				continue
			}
			sum := sha256.Sum256(data)
			if err := writeFileAtomicMode(path, append(sum[:], data...), 0600); err != nil {
				return nil, err
			}
			return data, nil
		}
		return nil, last
	})
	if err != nil {
		return 0, err
	}
	got := copy(buf, result.([]byte))
	if got != len(buf) {
		return got, io.EOF
	}
	return got, nil
}

// Count response bodies including interrupted requests. Log no content or keys.
func (s *safariSource) fetch(off, n int64) ([]byte, error) {
	req, err := http.NewRequest(http.MethodGet, safariURL, nil)
	if err != nil {
		return nil, err
	}
	span := fmt.Sprintf("%d-%d", off, off+n-1)
	req.Header.Set("Accept-Encoding", "identity")
	req.Header.Set("Range", "bytes="+span)
	req.Header.Set("If-Match", safariETag)
	s.requests.Add(1)
	res, err := s.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != http.StatusPartialContent || res.Header.Get("Content-Range") != fmt.Sprintf("bytes %s/%d", span, ipswSize) || res.Header.Get("ETag") != safariETag || res.ContentLength != n {
		return nil, fmt.Errorf("unexpected response for %s: %s %q length=%d etag=%q", span, res.Status, res.Header.Get("Content-Range"), res.ContentLength, res.Header.Get("ETag"))
	}
	data := make([]byte, n)
	got, err := io.ReadFull(res.Body, data)
	fmt.Printf("transfer %d\n", s.received.Add(int64(got)))
	if err != nil {
		return nil, err
	}
	return data, nil
}

// The table is a file selector only. Verify each segment through the existing
// AEA reader regardless of membership. No external trace is needed at runtime.
func safariProfile() (map[[16]byte]bool, error) {
	raw, err := base64.StdEncoding.DecodeString(safariPathTable)
	if err != nil || len(raw) != 8744*16 {
		return nil, fmt.Errorf("invalid 24B156 profile")
	}
	paths := make(map[[16]byte]bool, len(raw)/16)
	for len(raw) > 0 {
		paths[[16]byte(raw[:16])] = true
		raw = raw[16:]
	}
	if len(paths) != 8744 || !paths[safariPathID("sbin/launchd")] || !paths[safariPathID("usr/lib/dyld")] {
		return nil, fmt.Errorf("incomplete 24B156 profile")
	}
	return paths, nil
}

func safariPathID(name string) [16]byte {
	sum := sha256.Sum256([]byte(name))
	return [16]byte(sum[:16])
}

// Use the same executable prefixes as justSafariTrim. Resolve once for the
// read-only filter invoked during fresh selective phone extraction.
var safariExtensionKeep = justSafariKeep()

// Leave the previous selection unchanged for optional browser actions outside
// the already filtered ExtensionKit tree. Five navigation checks cannot cover
// the file picker, authentication, photos or sharing.
func safariOptionalProvider(path string) bool {
	if strings.HasPrefix(path, "System/Library/ExtensionKit/Extensions/") {
		return false
	}
	for _, feature := range []string{
		"Auth", "Credential", "credential", "Photo", "Camera", "FileProvider", "Share",
		"QuickLook", "Safari", "WebKit", "Password", "Document", "AutoFill", "Passkey",
	} {
		if strings.Contains(path, feature) {
			return true
		}
	}
	return false
}

// Keep the directory and symlink topology, complete staged applications, boot
// tools, registration metadata and the observed files. The OS cache still uses
// the normal whole-file rewriter. This experiment makes no missing-file fallback.
func safariKeep(path string, observed map[[16]byte]bool) bool {
	// Fresh 24B156 extraction only. Skip disabled same-name binaries, leaving
	// metadata, staged MobileSafari and the OS cryptex intact.
	// Recheck launch records and the five sites against ARM64 run 50654466495.
	if (strings.HasPrefix(path, "System/Library/") || strings.HasPrefix(path, "Applications/")) &&
		strings.Contains(path, ".appex/") {
		bundle, name := filepath.Base(filepath.Dir(path)), filepath.Base(path)
		if bundle == name+".appex" && !justSafariHit(safariExtensionKeep, bundle, name) && !safariOptionalProvider(path) {
			// These ran outside the pruned launch table in the two process
			// traces. Retain them without registering additional launch jobs.
			switch name {
			case "GAXAppWidgetExtension", "MusicRecognitionControls", "SleepWidgetExtension",
				"InCallActivitiesExtension", "BarcodeScannerWidgetExtension", "GCWidgets",
				"BatteriesWidgetExtension", "BatteriesAvocadoWidgetExtension", "AdaptiveMusicWidget",
				"AdaptiveMusicControl", "HearingWidgetExtension", "PeopleWidget_iOSExtension":
				return true
			}
			return false
		}
	}
	// Keep placeholder metadata for registration and Safari's own artwork.
	// Check the dock icon and all five destinations in the ARM64 UI run.
	if rel, ok := strings.CutPrefix(path, "System/Library/AppPlaceholders/"); ok &&
		!strings.HasPrefix(rel, "MobileSafari.app/") && !observed[safariPathID(path)] &&
		(strings.HasSuffix(rel, ".car") || strings.HasSuffix(rel, ".png")) {
		return false
	}
	if observed[safariPathID(path)] || filepath.Base(path) == "Info.plist" {
		return true
	}
	for _, prefix := range []string{"sbin/", "bin/", "private/etc/", "private/var/staged_system_apps/", "System/Library/xpc/", "System/Library/Filesystems/", "System/Library/LaunchDaemons/", "System/Library/CoreServices/SystemVersion", "System/Library/AppPlaceholders/", "Applications/SafariViewService.app/", "usr/lib/dyld"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}
