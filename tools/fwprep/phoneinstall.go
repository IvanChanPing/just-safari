// SPDX-License-Identifier: GPL-3.0-or-later

package main

// The phone install (`fwprep install -remote-ipsw URL -phone`): an iOS root for a phone with 3 GB free that runs Safari
// and holds only what Safari was seen to read. The IPSW is read in place on Apple's server.
//
//   - phone/keep.txt less phone/minus-*.txt: the files with contents, as recorded in CI boots (lazy-boot.yml). A name in
//     the list is the file's place in the installed root; "*" stands for an app container's UUID.
//   - The other files in the same folders, in those of phone/unread.txt and in phone/folders.txt's, are placeholders: name, size and mode, no contents,
//     marked with their inode (lazyAttr). ikernel fetches one when iOS first opens it (kernel/lazycache.cpp file), or, for
//     phone/minus-*.txt and the other apps' bundles, runs it: iOS opens those at every boot (LaunchServices) or with the
//     share sheet and does without what is in them.
//   - Other folders are not made, nor .lproj folders of languages the phone does not use.
//   - phone/holes.txt's files are sparse files with only the parts fetched that iOS was seen to read; ikernel fetches the others
//     when they are read (kernel/lazycache.h, holed files).
//   - The shared cache is lazy (kernel/lazycache.h): placeholders and pieces of 128 KiB, of which phone/pieces.txt's are
//     fetched now and the rest when touched. Up to 4 neighbours of one kind are one piece (pieceOrders): a phone's file
//     system spends 4 KiB on each file, and Android allows a process 65530 mappings.
//
// Afterwards iOS runs only with a filler beside it (`fwprep cachefill`).

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	apfs "github.com/blacktop/go-apfs"
	"github.com/blacktop/go-apfs/types"
	"golang.org/x/sys/unix"
)

var (
	//go:embed phone/keep.txt
	phoneKeepText string
	//go:embed phone/minus-programs.txt
	phoneMinusProgramsText string
	//go:embed phone/minus-context.txt
	phoneMinusContextText string
	//go:embed phone/unread.txt
	phoneUnreadText string
	//go:embed phone/folders.txt
	phoneFoldersText string
	//go:embed phone/holes.txt
	phoneHolesText string
	//go:embed phone/pieces.txt
	phonePiecesText string
)

const (
	phonePiece = 128 << 10
	// phoneInstallMark is in every root of a phone install; the app takes a root without it for none (Kernel.hasFirmware).
	phoneInstallMark = "System/Library/Caches/idroid/phone-install"
)

func textLines(text string) []string {
	return slices.DeleteFunc(strings.Split(text, "\n"), func(l string) bool { return l == "" || l[0] == '#' })
}

type phoneList struct {
	holes   map[string][]pieceRun // parts of 128 KiB to fetch now
	files   map[string]bool       // places in the root
	minus   map[string]bool
	parents map[string]bool // every folder above one of files
	folders map[string]bool
	lproj   map[string]bool
}

func newPhoneList(languages []string) *phoneList {
	l := &phoneList{map[string][]pieceRun{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{}, map[string]bool{"Base": true, "English": true, "en": true}}
	for _, f := range textLines(phoneKeepText) {
		l.files[f] = true
	}
	for _, f := range append(textLines(phoneMinusProgramsText), textLines(phoneMinusContextText)...) {
		delete(l.files, f)
		l.minus[f] = true
	}
	above := func(f string) {
		for d := filepath.Dir(f); d != "." && !l.parents[d]; d = filepath.Dir(d) {
			l.parents[d] = true
		}
	}
	for f := range l.files {
		above(f)
	}
	for _, line := range textLines(phoneHolesText) {
		path, runs, _ := strings.Cut(line, "\t")
		l.holes[path] = parseRuns(path, runs)
	}
	for _, f := range textLines(phoneUnreadText) { // iOS looks for a framework by its folder, whether or not it reads a file in it
		above(f)
	}
	for _, f := range textLines(phoneFoldersText) {
		l.folders[f] = true
	}
	for _, lang := range languages {
		lang = strings.ReplaceAll(lang, "-", "_")
		for ; lang != ""; lang = lang[:max(0, strings.LastIndexByte(lang, '_'))] { // zh_Hans_CN, zh_Hans, zh
			l.lproj[lang], l.lproj[strings.ReplaceAll(lang, "_", "-")] = true, true
		}
	}
	return l
}

const (
	stagedApps  = "private/var/staged_system_apps/"
	cryptexOS   = "private/preboot/Cryptexes/OS"
	cryptexApp  = "private/preboot/Cryptexes/App"
	appBundlesX = "private/var/containers/Bundle/Application/*/"
)

// place is where a volume's path ends up in the installed root, as the list has it: stageSystemApps moves the staged apps
// to containers.
func (l *phoneList) place(vol, rel string) string {
	switch vol {
	case "c":
		return cryptexOS + "/" + rel
	case "a":
		return cryptexApp + "/" + rel
	}
	if rest, ok := strings.CutPrefix(rel, stagedApps); ok {
		return appBundlesX + rest
	}
	return rel
}

func (l *phoneList) folder(vol, rel string) bool {
	if rest, ok := strings.CutPrefix(rel, stagedApps); ok && prunedPosterApps[strings.SplitN(rest, "/", 2)[0]] {
		return false // stageSystemApps would only put them aside
	}
	p := l.place(vol, rel)
	if l.parents[p] || l.folders[p] || rel+"/" == stagedApps {
		return true
	}
	if lang, ok := strings.CutSuffix(filepath.Base(rel), ".lproj"); ok {
		return l.lproj[lang]
	}
	// The Data volume's own folders, but not those inside other apps.
	return vol == "s" && strings.HasPrefix(rel, "private/") && !strings.HasPrefix(rel, stagedApps)
}

// contents: whether a file is fetched now. The Info.plist of bundles are read by this program too (justSafariTrim,
// stageSystemApps), which no filler helps.
func (l *phoneList) contents(vol, rel string) bool {
	return l.files[l.place(vol, rel)] || strings.HasSuffix(rel, ".appex/Info.plist") || strings.HasSuffix(rel, ".app/Info.plist")
}

func (l *phoneList) options(vol string) extractOptions {
	return extractOptions{
		filter: func(dir string, entries []apfs.Entry) []apfs.Entry {
			return slices.DeleteFunc(entries, func(e apfs.Entry) bool {
				rel := e.Name
				if dir != "" {
					rel = dir + "/" + e.Name
				}
				if e.Type == uint16(types.DT_DIR) {
					return !l.folder(vol, rel)
				}
				// The APFS driver's placeholder; the shared cache is made by lazyCache.
				return (vol == "s" && rel == ".file") || (vol == "c" && dir == iosCacheDir && strings.HasPrefix(e.Name, "dyld_shared_cache_"))
			})
		},
		lazy: func(rel string) string {
			if _, ok := l.holes[l.place(vol, rel)]; ok {
				return "h " + vol
			}
			if l.contents(vol, rel) {
				return ""
			}
			if p := l.place(vol, rel); l.minus[p] || (strings.HasPrefix(p, appBundlesX) && !strings.HasPrefix(p, appBundlesX+"MobileSafari.app/")) {
				return "x " + vol
			}
			return vol
		},
	}
}

// lazyCache makes the shared cache in dir: for each file a placeholder NAME of its size and NAME.pieces with an empty file
// for each piece, then the overlay files ikernel reads beside them (saveCPUFile).
func lazyCache(f *filler, dir string, hot map[string]map[uint64]bool) error {
	f.mu.Lock()
	vol, err := f.volume("c")
	var entries []apfs.Entry
	if err == nil {
		var top apfs.Entry
		if top, err = vol.Lookup(iosCacheDir); err == nil {
			entries, err = vol.ReadDirID(top.ID)
		}
	}
	f.mu.Unlock()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	if _, err := f.cacheFile("dyld_shared_cache_arm64e"); err != nil { // the images' table and the header first
		return err
	}
	n, pieces := 0, 0
	for _, e := range entries {
		if !cacheFileName.MatchString(e.Name) {
			continue
		}
		f.mu.Lock()
		raw, err := f.rawCache(e.Name)
		f.mu.Unlock()
		if err != nil {
			return fmt.Errorf("%s: %w", e.Name, err)
		}
		path := filepath.Join(dir, e.Name)
		if err := os.WriteFile(path, nil, 0o644); err != nil {
			return err
		}
		if err := os.Truncate(path, int64(raw.size)); err != nil {
			return err
		}
		if err := os.Mkdir(path+".pieces", 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(path+".pieces/size", []byte(strconv.Itoa(phonePiece)+"\n"), 0o644); err != nil {
			return err
		}
		orders := pieceOrders((raw.size+phonePiece-1)/phonePiece, hot[e.Name])
		for i := 0; i < len(orders); i += 1 << (orders[i] - '0') {
			if err := os.WriteFile(path+".pieces/"+strconv.Itoa(i), nil, 0o644); err != nil {
				return err
			}
			pieces++
		}
		if err := os.WriteFile(path+".pieces/orders", orders, 0o644); err != nil {
			return err
		}
		n++
	}
	fmt.Fprintf(os.Stderr, "fwprep: phone: %d lazy cache files in %d pieces\n", n, pieces)
	// saveCPUOverlay's files. It goes by the cache's UUID and reads its code; both are the filler's here.
	main := filepath.Join(f.headerDir(), "dyld_shared_cache_arm64e")
	hdr, err := os.ReadFile(main)
	if err != nil {
		return err
	}
	if id := hex.EncodeToString(hdr[0x58:0x68]); id != phoneCacheUUID {
		return fmt.Errorf("the shared cache is %s, expected %s", id, phoneCacheUUID)
	}
	defer func(was func(string, codePatch) error) { cpuCodeCheck = was }(cpuCodeCheck)
	cpuCodeCheck = f.checkCPUCode
	for _, name := range []string{cpuFile, cpuAppsFile, alwaysFile} {
		if err := saveCPUFile(main, dir, phoneCacheUUID, name); err != nil {
			return err
		}
	}
	return nil
}

// checkCPUCode is the function of that name for a lazy cache.
func (f *filler) checkCPUCode(path string, p codePatch) error {
	name := filepath.Base(path)
	pf, err := f.cacheFile(name)
	if err != nil {
		return err
	}
	size := uint64(len(p.words) * 4)
	for _, m := range pf.meta.plain {
		if m.initp&4 == 0 || p.addr < m.addr || size > m.size || p.addr-m.addr > m.size-size {
			continue
		}
		b, err := f.piece(name, m.foff+p.addr-m.addr, size)
		if err != nil {
			return err
		}
		if sum := sha256.Sum256(b); hex.EncodeToString(sum[:]) == p.sum {
			return nil
		}
	}
	return fmt.Errorf("%s: unexpected CPU patch target at %#x", name, p.addr)
}

// maxPieceOrder: pieces are merged up to 512 KiB. Larger ones would save another 14 MiB of inodes and cost that much with
// every untouched part a page of iOS's reaches.
const maxPieceOrder = 2

// pieceOrders is FILE.pieces/orders (kernel/lazycache.h) for a file of n pieces: neighbours that are all fetched now, or all
// not, are one.
func pieceOrders(n uint64, hot map[uint64]bool) []byte {
	out := make([]byte, n)
	var split func(at uint64, order uint)
	split = func(at uint64, order uint) {
		if at >= n {
			return
		}
		end, same := at+1<<order, true
		for i := at; i < end && same; i++ {
			same = i < n && hot[i] == hot[at]
		}
		if !same {
			split(at, order-1)
			split(at+1<<(order-1), order-1)
			return
		}
		for i := at; i < end; i++ {
			out[i] = '0' + byte(order)
		}
	}
	for at := uint64(0); at < n; at += 1 << maxPieceOrder {
		split(at, maxPieceOrder)
	}
	return out
}

type pieceRun struct {
	name     string
	from, to uint64 // pieces, to included
}

// hotPieces is phone/pieces.txt by file.
func hotPieces() (map[string]map[uint64]bool, error) {
	runs, err := phonePieces()
	out := map[string]map[uint64]bool{}
	for _, r := range runs {
		if out[r.name] == nil {
			out[r.name] = map[uint64]bool{}
		}
		for i := r.from; i <= r.to; i++ {
			out[r.name][i] = true
		}
	}
	return out, err
}

var pieceRunText = regexp.MustCompile(`^(\d+)(?:-(\d+))?$`)

// phonePieces is phone/pieces.txt in runs of at most 8 pieces, one read of the IPSW each, never across a multiple of 8: a
// merged piece is in one run.
func phonePieces() ([]pieceRun, error) {
	var out []pieceRun
	for _, line := range textLines(phonePiecesText) {
		name, list, ok := strings.Cut(line, " ")
		if !ok {
			return nil, fmt.Errorf("phone/pieces.txt: %q", line)
		}
		for _, r := range strings.Split(list, ",") {
			m := pieceRunText.FindStringSubmatch(r)
			if m == nil {
				return nil, fmt.Errorf("phone/pieces.txt: %s: %q", name, r)
			}
			a, _ := strconv.ParseUint(m[1], 10, 32)
			b := a
			if m[2] != "" {
				b, _ = strconv.ParseUint(m[2], 10, 32)
			}
			for a <= b {
				end := min(a|7, b)
				out = append(out, pieceRun{name, a, end})
				a = end + 1
			}
		}
	}
	return out, nil
}

// prefill fetches the pieces every boot of Safari was seen to use.
func (f *filler) prefill(dir string, progress func(done, total int64)) error {
	runs, err := phonePieces()
	if err != nil {
		return err
	}
	total := int64(0)
	for _, r := range runs {
		total += int64(r.to-r.from+1) * phonePiece
	}
	var next, done atomic.Int64
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for range workers {
		wg.Go(func() {
			for {
				i := next.Add(1) - 1
				if i >= int64(len(runs)) {
					return
				}
				if err := f.prefillRun(dir, runs[i]); err != nil {
					next.Store(int64(len(runs))) // the others stop as well
					errs <- fmt.Errorf("%s pieces %d-%d: %w", runs[i].name, runs[i].from, runs[i].to, err)
					return
				}
				progress(done.Add(int64(runs[i].to-runs[i].from+1)*phonePiece), total)
			}
		})
	}
	wg.Wait()
	close(errs)
	return <-errs
}

func (f *filler) prefillRun(dir string, r pieceRun) error {
	pf, err := f.cacheFile(r.name)
	if err != nil {
		return err
	}
	lo, hi := r.from*phonePiece, min((r.to+1)*phonePiece, pf.f.size)
	if lo >= hi {
		return fmt.Errorf("past the end (size %d)", pf.f.size)
	}
	b, err := f.piece(r.name, lo, hi-lo)
	if err != nil {
		return err
	}
	orders, err := os.ReadFile(filepath.Join(dir, r.name+".pieces/orders"))
	if err != nil {
		return err
	}
	for i := r.from; len(b) > 0; {
		k := uint64(1) << (orders[i] - '0')
		if i%k != 0 || i+k > r.to+1 {
			return fmt.Errorf("piece %d of %d does not fit the run", i, k)
		}
		n := min(len(b), int(k)*phonePiece)
		if err := os.WriteFile(filepath.Join(dir, r.name+".pieces", strconv.FormatUint(i, 10)), b[:n], 0o644); err != nil {
			return err
		}
		b = b[n:]
		i += k
	}
	return nil
}

// parseRuns is "0-5,7" as runs; a malformed one is left out (TestPhoneLists sees it).
func parseRuns(name, list string) []pieceRun {
	var out []pieceRun
	for _, r := range strings.Split(list, ",") {
		if m := pieceRunText.FindStringSubmatch(r); m != nil {
			a, _ := strconv.ParseUint(m[1], 10, 32)
			b := a
			if m[2] != "" {
				b, _ = strconv.ParseUint(m[2], 10, 32)
			}
			out = append(out, pieceRun{name, a, b})
		}
	}
	return out
}

// haveAttr has a bit for each 128 KiB of a holed file that is there (kernel/lazycache.cpp kHaveAttr).
const haveAttr = "user.idroid.have"

// makeHoles fetches the listed parts of the holed files and writes the list ikernel knows them by.
func makeHoles(f *filler, l *phoneList, root string) error {
	var list strings.Builder
	paths := make([]string, 0, len(l.holes))
	for p := range l.holes {
		paths = append(paths, p)
	}
	slices.Sort(paths)
	for _, p := range paths {
		f.mu.Lock()
		vol, err := f.volume("s") // all are the System volume's
		var e apfs.Entry
		if err == nil {
			e, err = vol.Lookup(p)
		}
		f.mu.Unlock()
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		path := filepath.Join(root, p)
		st, err := os.Stat(path)
		if err != nil {
			return err
		}
		size := uint64(st.Size())
		have := make([]byte, ((size+phonePiece-1)/phonePiece+7)/8)
		out, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		for _, r := range l.holes[p] {
			for i := r.from; i <= r.to && i*phonePiece < size && err == nil; i++ {
				var b []byte
				if b, err = f.part("s", e.ID, i*phonePiece, min(phonePiece, size-i*phonePiece)); err == nil {
					_, err = out.WriteAt(b, int64(i*phonePiece))
					have[i/8] |= 1 << (i % 8)
				}
			}
		}
		err = errors.Join(err, out.Sync(), unix.Fsetxattr(int(out.Fd()), haveAttr, have, 0), out.Close())
		if err != nil {
			return fmt.Errorf("%s: %w", p, err)
		}
		fmt.Fprintf(&list, "s %d %d %s\n", e.ID, size, p)
	}
	return writeFileAtomic(filepath.Join(root, filepath.Dir(phoneInstallMark), "holes"), []byte(list.String()))
}

func installPhone(url, firmware, root, ikernel, shell string, languages []string) error {
	fw := firmwares[phoneDevice]
	if err := os.RemoveAll(root); err != nil {
		return err
	}
	var current string
	var started time.Time
	f := newFiller(url, firmware)
	step := func(name string) {
		if current != "" {
			fmt.Fprintf(os.Stderr, "fwprep: %s took %s; %s\n", current, time.Since(started).Round(time.Millisecond), f.fetched())
		}
		current, started = name, time.Now()
		fmt.Println("step", name)
	}
	list := newPhoneList(languages)
	unpack := func(vol, dest string, progress func(files, bytes int64)) error {
		f.mu.Lock()
		im, err := f.image(vol)
		f.mu.Unlock()
		if err != nil {
			return err
		}
		return extract(im, "", dest, list.options(vol), progress)
	}

	step("system")
	if err := unpack("s", root, progressBytes); err != nil {
		return fmt.Errorf("system volume: %w", err)
	}
	step("cryptex")
	if err := unpack("c", filepath.Join(root, cryptexOS), progressBytes); err != nil {
		return fmt.Errorf("OS cryptex: %w", err)
	}
	if err := unpack("a", filepath.Join(root, cryptexApp), nil); err != nil { // small: no progress of its own, as in install
		return fmt.Errorf("App cryptex: %w", err)
	}

	step("cache")
	cacheDir := filepath.Join(root, cryptexOS, iosCacheDir)
	hot, err := hotPieces()
	if err != nil {
		return err
	}
	if err := lazyCache(f, cacheDir, hot); err != nil {
		return fmt.Errorf("shared cache: %w", err)
	}
	last := int64(0)
	var mu sync.Mutex
	if err := f.prefill(cacheDir, func(done, total int64) {
		mu.Lock()
		defer mu.Unlock()
		if done-last >= 4<<20 || done == total {
			last = done
			fmt.Printf("progress %d %d\n", done, total)
		}
	}); err != nil {
		return fmt.Errorf("shared cache: %w", err)
	}

	step("registry")
	idroid := filepath.Join(root, filepath.Dir(phoneInstallMark))
	if err := os.MkdirAll(idroid, 0o755); err != nil {
		return err
	}
	if err := makeHoles(f, list, root); err != nil {
		return fmt.Errorf("holed files: %w", err)
	}
	// `fwprep job` would otherwise look for code to patch in the placeholders.
	if err := writeFileAtomic(filepath.Join(idroid, "cache-patches.version"), []byte(phoneCachePatchVersion)); err != nil {
		return err
	}
	if _, err := ensureDeviceIdentity(root); err != nil {
		return fmt.Errorf("device identity: %w", err)
	}
	tree, err := f.archive.tree()
	if err != nil {
		return fmt.Errorf("device tree: %w", err)
	}
	treePath := filepath.Join(firmware, fw.deviceTree)
	if err := os.WriteFile(treePath, tree, 0o600); err != nil {
		return err
	}
	if err := installRegistry(root, treePath); err != nil {
		return fmt.Errorf("registry: %w", err)
	}

	step("data")
	if err := setShell(root, shell); err != nil {
		return err
	}
	// newfs_apfs runs under ikernel, on the lazy cache.
	ln, err := listenIn(cacheDir)
	if err != nil {
		return fmt.Errorf("filler: %w", err)
	}
	served := make(chan error, 1)
	go func() { served <- f.serve(ln) }()
	err = prepareData(root, ikernel, false, "no")
	ln.Close()
	<-served
	if err != nil {
		return fmt.Errorf("data volume: %w", err)
	}
	for _, name := range []string{".system-volume", "private/var/.data-volume"} {
		if err := os.WriteFile(filepath.Join(root, name), nil, 0o644); err != nil {
			return err
		}
	}
	if err := os.WriteFile(filepath.Join(root, phoneInstallMark), []byte("1\n"), 0o644); err != nil {
		return err
	}
	step("done")
	return nil
}

// phoneListProblems is what in the lists cannot be right, for the tests.
func phoneListProblems() []string {
	var out []string
	for _, f := range textLines(phoneKeepText + phoneUnreadText + phoneFoldersText) {
		if strings.HasPrefix(f, "/") || strings.HasSuffix(f, "/") || bytes.ContainsAny([]byte(f), "\t\r") || filepath.Clean(f) != f {
			out = append(out, f)
		}
	}
	return out
}
