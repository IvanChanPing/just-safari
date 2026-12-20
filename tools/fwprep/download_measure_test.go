// SPDX-License-Identifier: GPL-3.0-or-later

//go:build linux

package main

// TestDownloadMeasure answers Just Safari's deciding question (docs/lazy-download-research.md, O1): if the app
// downloaded from Apple only the parts of the firmware iOS actually used, how many bytes would that be?
//
// Phase 1, on the root a measure run just booted (idroid-safari.yml, app=measure): every file iOS read and did not
// write (access time >= JS_T0, modification time before it) is mapped and asked, page by page, which pages are in
// the page cache (mincore). The run dropped the page cache before boot, so these are the pages iOS (and ikernel)
// loaded, plus kernel read-ahead (an over-count, never an under-count).
//
// Phase 2 reads exactly those byte ranges again, from Apple's own IPSW over HTTP byte ranges (JS_IPSW_URL),
// through fwprep's real readers: parseLocalIPSW (zip), archiveKey + aea.Reader (decrypts only the 1 MiB segments
// a read touches), go-apfs (only the extents / 64 KiB compressed chunks a read touches). A recorder under all of
// them notes every byte range fetched from Apple, so the total includes the AEA cluster headers, the APFS
// metadata, and each touched segment whole: what a fetch-on-first-use download would really cost.
//
// Preinstalled apps: fwprep moves them from private/var/staged_system_apps (or Applications) into
// private/var/containers/Bundle/Application/<UUID>/ (data.go stageSystemApps); they are looked up where the image has
// them. The App cryptex (16 MB) and the device tree are counted whole. Files fwprep made itself are listed as
// "not in an image".
//
// Output in JS_OUT: download.txt (the answer), download-ranges.txt (merged IPSW byte ranges = the download list a
// lazy installer would fetch). Skipped unless JS_ROOT is set. Status: written 2026-12-19, not yet run.
import (
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"
	"unsafe"

	apfs "github.com/blacktop/go-apfs"
	"github.com/blacktop/go-apfs/types"
	"golang.org/x/sys/unix"

	"idroid/tools/fwprep/aea"
)

type dmUsed struct {
	rel      string
	size     int64
	runs     [][2]int64 // resident byte ranges [from, to)
	resident int64
}

// dmResident maps a file and asks mincore which of its pages are cached. x/sys has no Linux Mincore wrapper
// (v0.43/v0.50 have only SYS_MINCORE), so the system call is made directly. Mapping does not fault pages in.
func dmResident(path string, size, page int64) ([][2]int64, int64, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, 0, err
	}
	defer f.Close()
	data, err := unix.Mmap(int(f.Fd()), 0, int(size), unix.PROT_READ, unix.MAP_SHARED)
	if err != nil {
		return nil, 0, err
	}
	defer unix.Munmap(data)
	vec := make([]byte, (size+page-1)/page)
	if _, _, e := unix.Syscall(unix.SYS_MINCORE, uintptr(unsafe.Pointer(&data[0])), uintptr(len(data)), uintptr(unsafe.Pointer(&vec[0]))); e != 0 {
		return nil, 0, e
	}
	var runs [][2]int64
	var total int64
	for i := 0; i < len(vec); {
		if vec[i]&1 == 0 {
			i++
			continue
		}
		j := i
		for j < len(vec) && vec[j]&1 != 0 {
			j++
		}
		from, to := int64(i)*page, min(int64(j)*page, size)
		runs = append(runs, [2]int64{from, to})
		total += to - from
		i = j
	}
	return runs, total, nil
}

// dmHTTP is an io.ReaderAt over a URL with HTTP Range requests that records every range it fetched.
type dmHTTP struct {
	local  *os.File // Optional runner IPSW. Record the same offsets without fetching twice.
	url    string
	client *http.Client
	mu     sync.Mutex
	ranges [][2]int64
	reqs   int
}

func (h *dmHTTP) ReadAt(p []byte, off int64) (int, error) {
	if len(p) == 0 {
		return 0, nil
	}
	if h.local != nil {
		n, err := h.local.ReadAt(p, off)
		h.mu.Lock()
		h.ranges = append(h.ranges, [2]int64{off, off + int64(n)})
		h.reqs++
		h.mu.Unlock()
		return n, err
	}
	var last error
	for try := 0; try < 5; try++ {
		if try > 0 {
			time.Sleep(time.Duration(try) * 2 * time.Second)
		}
		req, err := http.NewRequest("GET", h.url, nil)
		if err != nil {
			return 0, err
		}
		req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+int64(len(p))-1))
		resp, err := h.client.Do(req)
		if err != nil {
			last = err
			continue
		}
		if resp.StatusCode != http.StatusPartialContent {
			resp.Body.Close()
			last = fmt.Errorf("range %d+%d: HTTP %d", off, len(p), resp.StatusCode)
			continue
		}
		n, err := io.ReadFull(resp.Body, p)
		resp.Body.Close()
		if err != nil {
			last = err
			continue
		}
		h.mu.Lock()
		h.ranges = append(h.ranges, [2]int64{off, off + int64(n)})
		h.reqs++
		h.mu.Unlock()
		return n, nil
	}
	return 0, last
}

// dmMerge sorts and merges ranges; returns them and their total length.
func dmMerge(in [][2]int64) ([][2]int64, int64) {
	r := append([][2]int64(nil), in...)
	sort.Slice(r, func(i, j int) bool { return r[i][0] < r[j][0] })
	var out [][2]int64
	var total int64
	for _, x := range r {
		if n := len(out); n > 0 && x[0] <= out[n-1][1] {
			out[n-1][1] = max(out[n-1][1], x[1])
			continue
		}
		out = append(out, x)
	}
	for _, x := range out {
		total += x[1] - x[0]
	}
	return out, total
}

func TestDownloadMeasure(t *testing.T) {
	root := os.Getenv("JS_ROOT")
	if root == "" {
		t.Skip("JS_ROOT not set")
	}
	t0, err := strconv.ParseInt(os.Getenv("JS_T0"), 10, 64)
	if err != nil {
		t.Fatalf("JS_T0: %v", err)
	}
	url, outDir := os.Getenv("JS_IPSW_URL"), os.Getenv("JS_OUT")
	page := int64(os.Getpagesize())

	// Phase 1: what iOS loaded.
	var used []dmUsed
	var residentAll int64
	walkErrs := 0
	// Each phase is a separate replay. Union the recorded offsets across phases
	// to account for shared archive metadata and repeated cache fills exactly once.
	if trace := os.Getenv("JS_PHASE"); trace != "" {
		var files []struct {
			Path string
			Size int64
			Runs [][2]int64
		}
		data, err := os.ReadFile(trace)
		if err != nil {
			t.Fatal(err)
		}
		if err := json.Unmarshal(data, &files); err != nil {
			t.Fatal(err)
		}
		for _, file := range files {
			for _, r := range file.Runs {
				if r[0] < 0 || r[0] >= r[1] || r[1] > file.Size {
					t.Fatalf("invalid trace span for %q", file.Path)
				}
			}
			runs, res := dmMerge(file.Runs)
			used = append(used, dmUsed{file.Path, file.Size, runs, res})
			residentAll += res
		}
	} else {
		filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil || !d.Type().IsRegular() {
				return nil
			}
			var st unix.Stat_t
			if unix.Lstat(p, &st) != nil || st.Atim.Sec < t0 || st.Mtim.Sec >= t0 || st.Size == 0 {
				return nil
			}
			runs, res, err := dmResident(p, st.Size, page)
			if err != nil {
				walkErrs++
				return nil
			}
			rel, _ := filepath.Rel(root, p)
			used = append(used, dmUsed{rel, st.Size, runs, res})
			residentAll += res
			return nil
		})
	}
	t.Logf("phase 1: %d files, %.3f GB (page %d, %d unreadable)", len(used), float64(residentAll)/1e9, page, walkErrs)

	// Phase 2: fetch exactly those bytes from Apple's IPSW through fwprep's own readers.
	fw := firmwares[phoneDevice]
	h := &dmHTTP{url: url, client: &http.Client{Timeout: 5 * time.Minute}}
	var size int64
	if path := os.Getenv("JS_LOCAL_IPSW"); path != "" {
		f, err := os.Open(path)
		if err != nil {
			t.Fatal(err)
		}
		defer f.Close()
		info, err := f.Stat()
		if err != nil {
			t.Fatal(err)
		}
		size, h.local = info.Size(), f
	} else {
		head, err := http.Head(url)
		if err != nil {
			t.Fatal(err)
		}
		head.Body.Close()
		size = head.ContentLength
	}
	if size != fw.ipswSize {
		t.Fatalf("IPSW size %d, expected %d", size, fw.ipswSize)
	}
	archive, err := parseLocalIPSW(h, size, fw.members())
	if err != nil {
		t.Fatal(err)
	}
	afterZip := len(h.ranges)
	// Include packed small members at their real offsets, including local ZIP headers.
	if h.local != nil {
		for _, name := range []string{archive.tree_, fw.appCryptexImage} {
			member := archive.members[name]
			start, err := member.DataOffset()
			if err != nil {
				t.Fatal(err)
			}
			h.ranges = append(h.ranges, [2]int64{start, start + int64(member.CompressedSize64)})
		}
	}
	open := func(name string) *apfs.Reader {
		r, n, err := archive.section(name)
		if err != nil {
			t.Fatal(err)
		}
		key, err := archiveKey(r, n, filepath.Join(t.TempDir(), name+".key"))
		if err != nil {
			t.Fatal(err)
		}
		ar, err := aea.NewReader(r, n, key, 1<<30)
		if err != nil {
			t.Fatal(err)
		}
		vr, err := apfs.OpenReader(ar, ar.Size())
		if err != nil {
			t.Fatal(err)
		}
		return vr
	}
	readers := map[string]*apfs.Reader{fw.systemImage: open(fw.systemImage), fw.cryptexImage: open(fw.cryptexImage)}

	const cx, cxAlt = "private/preboot/Cryptexes/OS/", "System/Volumes/Preboot/Cryptexes/OS/"
	const app, appAlt = "private/preboot/Cryptexes/App/", "System/Volumes/Preboot/Cryptexes/App/"
	const bundles = "private/var/containers/Bundle/Application/"
	type where struct{ image, path string }
	locate := func(rel string) []where {
		for _, p := range []string{cx, cxAlt} {
			if rest, ok := strings.CutPrefix(rel, p); ok {
				return []where{{fw.cryptexImage, rest}}
			}
		}
		if rest, ok := strings.CutPrefix(rel, bundles); ok {
			if parts := strings.SplitN(rest, "/", 2); len(parts) == 2 {
				return []where{{fw.systemImage, "private/var/staged_system_apps/" + parts[1]}, {fw.systemImage, "Applications/" + parts[1]}}
			}
		}
		return []where{{fw.systemImage, rel}}
	}

	area := map[string]int64{}
	var notFound []dmUsed
	type top struct {
		u    dmUsed
		w    where
		ferr string
	}
	var tops []top
	buf := make([]byte, 8<<20)
	for i, u := range used {
		if i%1000 == 0 {
			t.Logf("phase 2: %d/%d files, %d requests", i, len(used), h.reqs)
		}
		if strings.HasPrefix(u.rel, app) || strings.HasPrefix(u.rel, appAlt) {
			area["App cryptex (downloaded whole, 16 MB)"] += u.resident
			continue
		}
		var hit *where
		var f *apfs.File
		for _, w := range locate(u.rel) {
			e, err := readers[w.image].Lookup(w.path)
			if err != nil || e.Type != uint16(types.DT_REG) {
				continue
			}
			if f, err = readers[w.image].OpenFileID(e.ID); err == nil {
				hit = &w
				break
			}
		}
		if hit == nil {
			notFound = append(notFound, u)
			area["not in an image (made by fwprep)"] += u.resident
			continue
		}
		name := "system volume"
		if hit.image == fw.cryptexImage {
			name = "OS cryptex"
		}
		area[name] += u.resident
		ferr := ""
		for _, run := range u.runs {
			if run[1] > f.Size && h.local != nil {
				t.Fatalf("range exceeds original image file %q", u.rel)
			}
			for off := run[0]; off < min(run[1], f.Size); {
				n := min(int64(len(buf)), min(run[1], f.Size)-off)
				if got, err := f.ReadAt(buf[:n], off); int64(got) != n || (err != nil && err != io.EOF) {
					if h.local != nil || err == nil {
						t.Fatalf("incomplete replay %q at %d: %d/%d (%v)", u.rel, off, got, n, err)
					}
					ferr = err.Error()
					break
				}
				off += n
			}
		}
		tops = append(tops, top{u, *hit, ferr})
	}

	// The answer.
	spans := map[string][2]int64{}
	for _, name := range []string{fw.systemImage, fw.cryptexImage} {
		zf := archive.members[name]
		off, _ := zf.DataOffset()
		spans[name] = [2]int64{off, off + int64(zf.CompressedSize64)}
	}
	merged, total := dmMerge(h.ranges)
	per := map[string]int64{}
	for _, r := range merged {
		placed := false
		for name, s := range spans {
			if a, b := max(r[0], s[0]), min(r[1], s[1]); a < b {
				per[name] += b - a
				placed = true
			}
		}
		if !placed {
			per["zip directory"] += r[1] - r[0]
		}
	}
	var rep strings.Builder
	if h.local != nil {
		fmt.Fprintf(&rep, "Local cache-fill replay including read-ahead. Unique packed bytes %d. Unmapped files %d, unmapped bytes %d.\n", total, len(notFound), area["not in an image (made by fwprep)"])
		for _, u := range notFound {
			fmt.Fprintf(&rep, "unmapped %d %q\n", u.resident, u.rel)
		}
	} else {
		fmt.Fprintf(&rep, "Just Safari download measurement (TestDownloadMeasure)\n")
		fmt.Fprintf(&rep, "used by iOS: %d files, %.3f GB in memory (incl. kernel read-ahead)\n", len(used), float64(residentAll)/1e9)
		for k, v := range area {
			fmt.Fprintf(&rep, "  %s: %.3f GB in memory\n", k, float64(v)/1e9)
		}
		fmt.Fprintf(&rep, "fetched from Apple's IPSW to serve exactly those bytes: %.3f GB in %d requests (%d for the zip directory)\n", float64(total)/1e9, h.reqs, afterZip)
		for k, v := range per {
			fmt.Fprintf(&rep, "  %s: %.3f GB\n", k, float64(v)/1e9)
		}
		whole := total + int64(fw.appCryptexSize) + int64(fw.deviceTreeSize)
		fmt.Fprintf(&rep, "plus App cryptex %.3f GB and device tree (whole): first download = %.3f GB (target < 1 GB)\n", float64(fw.appCryptexSize)/1e9, float64(whole)/1e9)
		fmt.Fprintf(&rep, "not in an image: %d files\n", len(notFound))
		sort.Slice(tops, func(i, j int) bool { return tops[i].u.resident > tops[j].u.resident })
		fmt.Fprintf(&rep, "largest used files (MB in memory / MB size / image path):\n")
		for i, x := range tops {
			if i == 60 {
				break
			}
			fmt.Fprintf(&rep, "%9.2f %9.2f %s:%s %s\n", float64(x.u.resident)/1e6, float64(x.u.size)/1e6, x.w.image, x.w.path, x.ferr)
		}
		sort.Slice(notFound, func(i, j int) bool { return notFound[i].resident > notFound[j].resident })
		for i, u := range notFound {
			if i == 30 {
				break
			}
			fmt.Fprintf(&rep, "not in image: %9.2f MB %s\n", float64(u.resident)/1e6, u.rel)
		}
	}
	t.Log("\n" + rep.String())
	if outDir != "" {
		if err := os.WriteFile(filepath.Join(outDir, "download.txt"), []byte(rep.String()), 0o644); err != nil {
			t.Fatal(err)
		}
		var rl strings.Builder
		for _, r := range merged {
			fmt.Fprintf(&rl, "%d %d\n", r[0], r[1]-r[0])
		}
		if err := os.WriteFile(filepath.Join(outDir, "download-ranges.txt"), []byte(rl.String()), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}
