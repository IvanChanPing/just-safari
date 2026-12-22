// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Just Safari (owner order 2026-12-20, phone with 3 GB free): `install -remote-ipsw URL` reads
// the IPSW in place on Apple's server with HTTP Range requests instead of downloading its 10.8 GB
// first. The zip directory, the AEA images' headers, the APFS metadata on the way to the kept
// files and those files' own segments are all that is fetched: Safari.app, usr/lib/dyld,
// sbin/launchd and the main shared-cache file (dyld_shared_cache_arm64e), what the root keeps
// after install's last step anyway. Go's net/http does the ranges; no library is needed.

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	apfs "github.com/blacktop/go-apfs"
)

// The files a remote install fetches, by volume (paths in the image). Safari is a staged system
// app: whichever of the two places the System volume has it in.
var (
	// System/Cryptexes/OS: the volume's link to the OS cryptex, where ikernel looks for the shared
	// cache (kernel/loader.cpp shared_cache_dir); without it boot stops before launchd (phone 2026-12-20).
	remoteSystemKeep  = []string{"usr/lib/dyld", "sbin/launchd", "System/Cryptexes/OS","private/var/staged_system_apps/MobileSafari.app", "Applications/MobileSafari.app"}
	remoteCryptexKeep = []string{iosCacheDir + "/dyld_shared_cache_arm64e"}
)

// remoteExtras are the -remote-extra paths, relative to the root (cryptex ones under the OS
// cryptex's place in it): fetched by the remote install and spared by install's last step. The
// owner's build-by-build loop (2026-12-20) adds here only what a boot's error names.
var remoteExtras []string

func addRemoteExtra(list string) {
	for _, p := range strings.Split(list, ",") {
		p = strings.Trim(strings.TrimSpace(p), "/")
		if p == "" {
			continue
		}
		if c, ok := strings.CutPrefix(p, "cryptex:"); ok {
			c = strings.Trim(c, "/")
			remoteCryptexKeep = append(remoteCryptexKeep, c)
			remoteExtras = append(remoteExtras, "private/preboot/Cryptexes/OS/"+c)
		} else {
			remoteSystemKeep = append(remoteSystemKeep, p)
			remoteExtras = append(remoteExtras, p)
		}
	}
	if len(remoteExtras) > 0 {
		fmt.Fprintf(os.Stderr, "fwprep: remote: also keeping %s\n", strings.Join(remoteExtras, ", "))
	}
}

// remoteExtraKept: whether path (in root) is, or is under, an extra kept path.
func remoteExtraKept(root, path string) bool {
	rel, ok := strings.CutPrefix(path, strings.TrimSuffix(root, "/")+"/")
	if !ok {
		return false
	}
	for _, k := range remoteExtras {
		if rel == k || strings.HasPrefix(rel, k+"/") {
			return true
		}
	}
	return false
}

// remoteIPSW is an io.ReaderAt over the IPSW's URL. Safe for concurrent use (extract's workers).
type remoteIPSW struct {
	url    string
	size   int64
	client *http.Client
	reqs   atomic.Int64
	bytes  atomic.Int64
	seen   sync.Map     // offsets read
	again  atomic.Int64 // bytes read at an offset read before
}

// openRemoteIPSW checks the server has the IPSW install expects (its size) and takes ranges.
func openRemoteIPSW(url string, want int64) (*remoteIPSW, error) {
	h := &remoteIPSW{url: url, client: &http.Client{Timeout: 3 * time.Minute}}
	resp, err := h.client.Head(url)
	if err != nil {
		return nil, fmt.Errorf("remote IPSW: %w", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("remote IPSW: HEAD %s: HTTP %d", url, resp.StatusCode)
	}
	if resp.ContentLength != want {
		return nil, fmt.Errorf("remote IPSW: wrong size %d (expected %d)", resp.ContentLength, want)
	}
	if !strings.Contains(resp.Header.Get("Accept-Ranges"), "bytes") {
		fmt.Fprintf(os.Stderr, "fwprep: remote IPSW: server sent no Accept-Ranges: bytes (%q); trying ranges anyway\n", resp.Header.Get("Accept-Ranges"))
	}
	h.size = want
	return h, nil
}

func (h *remoteIPSW) ReadAt(p []byte, off int64) (int, error) {
	if off < 0 {
		return 0, fmt.Errorf("remote IPSW: negative offset %d", off)
	}
	if off >= h.size {
		return 0, io.EOF
	}
	want, short := p, false
	if int64(len(p)) > h.size-off {
		want, short = p[:h.size-off], true
	}
	if len(want) == 0 {
		return 0, nil
	}
	var last error
	for try := 0; try < 6; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try*try) * time.Second) // 1, 4, 9, 16, 25 s: a phone's network drops for a moment
		}
		req, err := http.NewRequest("GET", h.url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(want))-1))
		resp, err := h.client.Do(req)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			last = fmt.Errorf("range %d+%d: HTTP %d", off, len(want), resp.StatusCode)
			continue
		}
		n, err := io.ReadFull(resp.Body, want)
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		h.reqs.Add(1)
		h.bytes.Add(int64(n))
		if _, was := h.seen.LoadOrStore(off, true); was {
			h.again.Add(int64(n))
		}
		if short {
			return n, io.EOF
		}
		return n, nil
	}
	return 0, fmt.Errorf("remote IPSW %s: %w", h.url, last)
}

// report goes to stderr, which is fwprep.log (sent to the log server when setup fails).
func (h *remoteIPSW) report() {
	fmt.Fprintf(os.Stderr, "fwprep: remote IPSW: %d requests, %d bytes fetched\n", h.reqs.Load(), h.bytes.Load())
}

// keepOnly narrows a volume's walk to the kept paths: the directories on the way to them, and
// everything under them.
func keepOnly(next entryFilter, keep []string) entryFilter {
	return func(dir string, entries []apfs.Entry) []apfs.Entry {
		if next != nil {
			entries = next(dir, entries)
		}
		return slices.DeleteFunc(entries, func(e apfs.Entry) bool {
			rel := e.Name
			if dir != "" {
				rel = dir + "/" + e.Name
			}
			for _, k := range keep {
				if rel == k || strings.HasPrefix(k, rel+"/") || strings.HasPrefix(rel, k+"/") {
					return false
				}
			}
			return true
		})
	}
}

// patchMainCache is patchCache for a root with only the main cache file: the same code patches
// in that file. The idroid-* restore files patchCache also writes need the subcaches, and
// install's last step deletes them anyway.
func patchMainCache(dir string) error {
	// Every cache file the install kept (the main one, and the subcaches -remote-extra added),
	// patched as patchCache patches them.
	selectCodePatches(dir)
	all, err := filepath.Glob(filepath.Join(dir, "dyld_shared_cache_arm64e*"))
	if err != nil {
		return err
	}
	for _, p := range all {
		if !cacheFileName.MatchString(filepath.Base(p)) {
			continue
		}
		if err := mapFile(p, func(b []byte) error {
			if !strings.HasPrefix(string(b[:7]), "dyld_v1") {
				return nil
			}
			_, err := applyCodePatches(b)
			return err
		}); err != nil {
			return fmt.Errorf("%s: %w", filepath.Base(p), err)
		}
	}
	return nil
}

// stageSafari puts Safari where prepareData's stageSystemApps does on a whole install: in a
// bundle container of its own under private/var/containers/Bundle/Application.
func stageSafari(root string) error {
	bundles := filepath.Join(root, "private/var/containers/Bundle/Application")
	for _, rel := range []string{"private/var/staged_system_apps/MobileSafari.app", "Applications/MobileSafari.app"} {
		src := filepath.Join(root, rel)
		if fi, err := os.Lstat(src); err != nil || !fi.IsDir() {
			continue
		}
		id, err := appBundleID(src)
		if err != nil {
			return fmt.Errorf("read MobileSafari.app Info.plist: %w", err)
		}
		fmt.Fprintf(os.Stderr, "fwprep: remote: Safari (%s) from %s\n", id, rel)
		return stageIntoBundleContainer(src, bundles, id, map[string]string{}, true)
	}
	return fmt.Errorf("MobileSafari.app is in neither private/var/staged_system_apps nor Applications of the System volume")
}
