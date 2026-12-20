// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"crypto/sha256"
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

// The first selective-install experiment runs on an empty ARM64 runner. Do not
// follow redirects or accept an entire archive if the CDN ignores a Range.
// The research ceiling is half the archive, independent of the phone's 1 GB limit.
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
			if s.reserved.Add(n) > ipswSize/2 {
				return nil, fmt.Errorf("selective install exceeded research ceiling")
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
	s.received.Add(int64(got))
	if err != nil {
		return nil, err
	}
	return data, nil
}

// Keep the directory and symlink topology, complete staged applications, boot
// tools, registration metadata and the observed files. The OS cache still uses
// the normal whole-file rewriter. This experiment makes no missing-file fallback.
func safariKeep(path string, observed map[string]bool) bool {
	if observed[path] || filepath.Base(path) == "Info.plist" {
		return true
	}
	for _, prefix := range []string{"sbin/", "bin/", "private/etc/", "private/var/staged_system_apps/", "System/Library/xpc/", "System/Library/Filesystems/", "System/Library/LaunchDaemons/", "System/Library/CoreServices/SystemVersion", "System/Library/AppPlaceholders/", "Applications/SafariViewService.app/", "usr/lib/dyld"} {
		if strings.HasPrefix(path, prefix) {
			return true
		}
	}
	return false
}
