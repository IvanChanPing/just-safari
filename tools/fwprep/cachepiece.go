// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Slice 2 of docs/lazy-cache-plan.md: prepare ONE piece of a shared-cache file from the raw
// (unprepared) file, so the lazy cache can be filled from Apple's IPSW piece by piece instead of
// from a whole prepared copy. preparePiece applies to [lo, hi) exactly what prepareCacheFile and
// applyCodePatches apply to the whole file:
//   - slide v5: every rebase chain stays in its page, so the pages touching the piece are walked
//     and the words inside the piece are written;
//   - in each executable mapping, tpidrro (one word at a time) and then the instruction rewrites
//     of rewriteImage / rewriteStubs, over the instruction sections that the whole-file pass finds;
//   - the code patches whose words fall in the piece.
// What it needs outside the piece (the header, the mapping and slide tables, each image's load
// commands, a neighbour word of emptySlotCheck or a stub) is read from the raw file.
// The images of a file are not found by scanning every 4 KiB of it, as rewriteCode does (that is
// the whole file): they are the main cache's image table (header 0x1c0, dyld_cache_image_info).
// `fwprep cachepiece-check` proves the two agree, byte for byte, on whole files.

import (
	"bufio"
	"bytes"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

type pieceSection struct{ from, to uint64 } // file offsets of an instruction section

type pieceExec struct {
	m        mapping
	sections []pieceSection
	images   int
}

type pieceSlide struct {
	m    mapping
	info []byte // the mapping's slide info (sfoff, sfsize)
}

// pieceMeta is what preparePiece needs of one raw cache file.
type pieceMeta struct {
	size  uint64
	slide []pieceSlide
	exec  []pieceExec
	plain []mapping
}

// rawWord reads a little-endian word of the raw file.
func rawWord(r io.ReaderAt, off uint64, n int) (uint64, error) {
	var b [8]byte
	if _, err := r.ReadAt(b[:n], int64(off)); err != nil {
		return 0, err
	}
	if n == 4 {
		return uint64(le.Uint32(b[:])), nil
	}
	return le.Uint64(b[:]), nil
}

// pieceMappings is slideMappings / plainMappings for a file of size bytes of which hdr is the start.
func pieceMappings(hdr []byte, size uint64, slide bool) ([]mapping, error) {
	offPos, countPos, entry := 0x10, 0x14, 32
	if slide {
		offPos, countPos, entry = 0x138, 0x13c, 56
	}
	off, count, err := mappingTable(hdr, offPos, countPos, entry)
	if err != nil || (slide && off == 0) {
		return nil, err
	}
	var out []mapping
	for i := uint32(0); i < count; i++ {
		p := hdr[off+i*uint32(entry):]
		m := mapping{addr: le.Uint64(p), size: le.Uint64(p[8:]), foff: le.Uint64(p[16:])}
		if slide {
			m.sfoff, m.sfsize, m.initp = le.Uint64(p[24:]), le.Uint64(p[32:]), le.Uint32(p[52:])
		} else {
			m.initp = le.Uint32(p[28:])
		}
		if m.foff > size || m.size > size-m.foff || (m.sfsize != 0 && (m.sfoff > size || m.sfsize > size-m.sfoff)) {
			return nil, fmt.Errorf("cache mapping %d (at %#x) is out of range", i, m.addr)
		}
		out = append(out, m)
	}
	return out, nil
}

// mainImages is the main cache file's image addresses (dyld_cache_header imagesOffset/imagesCount
// at 0x1c0; dyld_cache_image_info is 32 bytes, its address first). kernel/loader.cpp reads the same.
func mainImages(main io.ReaderAt) ([]uint64, error) {
	var h [8]byte
	if _, err := main.ReadAt(h[:], 0x1c0); err != nil {
		return nil, err
	}
	off, count := le.Uint32(h[:]), le.Uint32(h[4:])
	if count == 0 || count > 1<<20 {
		return nil, fmt.Errorf("main cache: %d images", count)
	}
	tab := make([]byte, int(count)*32)
	if _, err := main.ReadAt(tab, int64(off)); err != nil {
		return nil, err
	}
	out := make([]uint64, count)
	for i := range out {
		out[i] = le.Uint64(tab[i*32:])
	}
	return out, nil
}

// readPieceMeta reads what preparePiece needs of the raw file r (size bytes).
func readPieceMeta(r io.ReaderAt, size uint64, images []uint64) (*pieceMeta, error) {
	n := uint64(0x10000)
	if n > size {
		n = size
	}
	hdr := make([]byte, n)
	if _, err := r.ReadAt(hdr, 0); err != nil && err != io.EOF {
		return nil, err
	}
	if !strings.HasPrefix(string(hdr[:7]), "dyld_v1") {
		return nil, fmt.Errorf("not a dyld cache file")
	}
	meta := &pieceMeta{size: size}
	slide, err := pieceMappings(hdr, size, true)
	if err != nil {
		return nil, err
	}
	for _, m := range slide {
		if m.sfsize == 0 {
			continue
		}
		info := make([]byte, m.sfsize)
		if _, err := r.ReadAt(info, int64(m.sfoff)); err != nil && err != io.EOF {
			return nil, err
		}
		meta.slide = append(meta.slide, pieceSlide{m, info})
	}
	if meta.plain, err = pieceMappings(hdr, size, false); err != nil {
		return nil, err
	}
	for _, m := range meta.plain {
		if m.initp&4 == 0 {
			continue
		}
		e := pieceExec{m: m}
		end := m.foff + m.size
		for _, a := range images {
			if a < m.addr || a >= m.addr+m.size || (a-m.addr)%0x1000 != 0 {
				continue
			}
			h := m.foff + a - m.addr
			if h+32 > end {
				continue
			}
			var mh [32]byte
			if _, err := r.ReadAt(mh[:], int64(h)); err != nil {
				return nil, err
			}
			if le.Uint32(mh[:]) != machMagic64 || le.Uint32(mh[4:]) != cpuTypeArm64 {
				continue
			}
			e.images++
			secs, err := imageSections(r, m, h, mh[:])
			if err != nil {
				return nil, err
			}
			e.sections = append(e.sections, secs...)
		}
		meta.exec = append(meta.exec, e)
	}
	return meta, nil
}

// imageSections is rewriteImage's choice of sections, as file offsets, for the image at h in m.
func imageSections(r io.ReaderAt, m mapping, h uint64, mh []byte) ([]pieceSection, error) {
	end := m.foff + m.size
	ncmds, sizeofcmds := le.Uint32(mh[16:]), uint64(le.Uint32(mh[20:]))
	cmdsEnd := h + 32 + sizeofcmds
	if cmdsEnd > end {
		return nil, nil
	}
	buf := make([]byte, 32+sizeofcmds) // the header and its load commands, at offsets relative to h
	if _, err := r.ReadAt(buf, int64(h)); err != nil {
		return nil, err
	}
	var cmds [][3]uint64
	for i, lc := uint32(0), uint64(32); i < ncmds && lc+8 <= uint64(len(buf)); i++ {
		cmd, size := le.Uint32(buf[lc:]), uint64(le.Uint32(buf[lc+4:]))
		if size < 8 || lc+size > uint64(len(buf)) {
			break
		}
		cmds = append(cmds, [3]uint64{lc, uint64(cmd), size})
		lc += size
	}
	if codeKeep[installName(buf, cmds)] {
		return nil, nil
	}
	var out []pieceSection
	for _, c := range cmds {
		lc, size := c[0], c[2]
		if c[1] != lcSegment64 || size < 72 {
			continue
		}
		nsects := uint64(le.Uint32(buf[lc+64:]))
		for s := lc + 72; s+80 <= lc+size && nsects > 0; s, nsects = s+80, nsects-1 {
			addr, ssize, flags := le.Uint64(buf[s+32:]), le.Uint64(buf[s+40:]), le.Uint32(buf[s+64:])
			if flags&(sectInstrPure|sectInstrSome) == 0 || addr < m.addr || addr+ssize > m.addr+m.size {
				continue
			}
			from := m.foff + addr - m.addr
			out = append(out, pieceSection{from, from + ssize})
		}
	}
	return out, nil
}

// preparePiece returns bytes [lo, hi) of the prepared file, made from the raw file r.
func preparePiece(r io.ReaderAt, meta *pieceMeta, lo, hi uint64, o Options) ([]byte, error) {
	if hi > meta.size {
		hi = meta.size
	}
	b := make([]byte, hi-lo)
	if _, err := r.ReadAt(b, int64(lo)); err != nil && err != io.EOF {
		return nil, err
	}
	// A word of the raw file, from b when it is in the piece (b is still raw where it is read).
	word := func(off uint64, n int) (uint64, error) {
		if off >= lo && off+uint64(n) <= hi {
			if n == 4 {
				return uint64(le.Uint32(b[off-lo:])), nil
			}
			return le.Uint64(b[off-lo:]), nil
		}
		return rawWord(r, off, n)
	}
	// Slide v5 (applySlideV5): walk each chain whose page meets the piece.
	for _, s := range meta.slide {
		info, m := s.info, s.m
		if len(info) < 24 || le.Uint32(info) != 5 {
			return nil, fmt.Errorf("slide info of mapping at %#x is not v5", m.addr)
		}
		pageSize, count, valueAdd := uint64(le.Uint32(info[4:])), le.Uint32(info[8:]), le.Uint64(info[16:])
		if uint64(count)*2+24 > uint64(len(info)) {
			return nil, fmt.Errorf("slide info page table out of range (mapping at %#x)", m.addr)
		}
		first, last := uint64(0), uint64(count)
		if lo > m.foff {
			first = (lo - m.foff) / pageSize
		}
		if hi <= m.foff {
			continue
		}
		if l := (hi - m.foff + pageSize - 1) / pageSize; l < last {
			last = l
		}
		for page := first; page < last; page++ {
			start := le.Uint16(info[24+page*2:])
			if start == pageAttrNoRebase {
				continue
			}
			loc := m.foff + page*pageSize + uint64(start)
			for {
				if loc+8 > meta.size {
					return nil, fmt.Errorf("rebase chain out of range (mapping at %#x)", m.addr)
				}
				raw, err := word(loc, 8)
				if err != nil {
					return nil, err
				}
				offset, next := raw&(1<<34-1), (raw>>52)&0x7FF
				value := (valueAdd + offset) | ((raw>>34)&0xFF)<<56
				if raw>>63 != 0 {
					value = valueAdd + offset
				}
				if loc >= lo && loc+8 <= hi {
					le.PutUint64(b[loc-lo:], value)
				}
				if next == 0 {
					break
				}
				loc += next * 8
			}
		}
	}
	// The executable mappings: tpidrro over the whole mapping, then the instruction rewrites.
	for _, e := range meta.exec {
		m := e.m
		a, z := max(lo, m.foff), min(hi, m.foff+m.size)
		if a >= z {
			continue
		}
		for off := a + (4-(a-m.foff)%4)%4; off+4 <= z; off += 4 {
			if w := le.Uint32(b[off-lo:]); w&mrsTpidrroMask == mrsTpidrro {
				le.PutUint32(b[off-lo:], movFromX18|(w&0x1F))
			}
		}
		for _, s := range e.sections {
			sa, sz := max(a, s.from), min(z, s.to)
			for off := sa + (4-(sa-s.from)%4)%4; off+4 <= sz; off += 4 {
				w := le.Uint32(b[off-lo:])
				p := plainPauth(w)
				if p == 0 && o.NoPauth && w&xpacdMask == xpaci {
					p = insnNop
				}
				if p == 0 && o.Ldar {
					p = plainLdapr(w)
				}
				if p == 0 && o.NoLse2 {
					var err error
					if p, err = pieceEmptySlotCheck(word, w, off, s.from, s.to); err != nil {
						return nil, err
					}
				}
				if p == 0 && o.SoftPacga {
					p = softPacga(w)
				}
				if p != 0 {
					le.PutUint32(b[off-lo:], p)
				}
			}
		}
		if e.images == 0 && o.NoPauth {
			// rewriteStubs: LDR X16,[X17] then BRAA X16,X17; the BRAA is rewritten.
			for off := max(a, m.foff+4) - (max(a, m.foff+4)-m.foff)%4; off+4 <= z && off+4 <= m.foff+m.size; off += 4 {
				if off < a || off < m.foff+4 {
					continue
				}
				if le.Uint32(b[off-lo:]) != stubBranch {
					continue
				}
				prev, err := word(off-4, 4)
				if err != nil {
					return nil, err
				}
				if uint32(prev) == stubLoad {
					le.PutUint32(b[off-lo:], plainPauth(stubBranch))
				}
			}
		}
	}
	// The code patches (applyCodePatches): the words of each that fall in the piece.
	for i := range activePatches {
		p := &activePatches[i]
		if p.cpuSubcache != "" {
			continue
		}
		for _, m := range meta.plain {
			if p.addr < m.addr || p.addr >= m.addr+m.size {
				continue
			}
			off := m.foff + p.addr - m.addr
			for i, w := range p.words {
				at := off + uint64(i)*4
				if at >= lo && at+4 <= hi {
					le.PutUint32(b[at-lo:], w)
				}
			}
			break
		}
	}
	return b, nil
}

// pieceEmptySlotCheck is emptySlotCheck with the file's words read through word.
func pieceEmptySlotCheck(word func(uint64, int) (uint64, error), w uint32, off, start, end uint64) (uint32, error) {
	if w != bucketSign || off < start+12 {
		return 0, nil
	}
	get := func(at uint64) (uint32, error) { v, err := word(at, 4); return uint32(v), err }
	l, err := get(off - 12)
	if err != nil || l != bucketLoad {
		return 0, err
	}
	c, err := get(off - 8)
	if err != nil || c != bucketCompare {
		return 0, err
	}
	bne, err := get(off - 4)
	if err != nil || bne&branchCondMask != branchNE {
		return 0, err
	}
	target := func(at uint64, w uint32) uint64 { return at + uint64(int64(int32(w<<8)>>13)*4) }
	next := target(off-4, bne)
	if next < start || next+4 > end {
		return 0, nil
	}
	cbz, err := get(next)
	if err != nil || cbz&branchCondMask != cbzX9 {
		return 0, err
	}
	return cbz64(off, 17, target(next, cbz)), nil
}

// scanImageHeaders is rewriteCode's way of finding images (a Mach-O header at each 4 KiB of an
// executable mapping): the check that the image table finds the same ones.
func scanImageHeaders(b []byte, m mapping) []uint64 {
	var out []uint64
	for h := m.foff; h+32 <= m.foff+m.size; h += 0x1000 {
		if le.Uint32(b[h:]) == machMagic64 && le.Uint32(b[h+4:]) == cpuTypeArm64 {
			out = append(out, h)
		}
	}
	return out
}

// cachePieceCheck: `fwprep cachepiece-check -remote-ipsw URL -work DIR FILE...`. Each FILE (a cache
// file name, e.g. dyld_shared_cache_arm64e.01) is copied raw out of the IPSW's OS cryptex into
// DIR, prepared whole as install prepares it, and compared piece by piece with preparePiece, once
// with the default options and once with every option on. Exit status 1 on any difference.
func cachePieceCheck(args []string) error {
	fl := flag.NewFlagSet("cachepiece-check", flag.ExitOnError)
	remote := fl.String("remote-ipsw", "", "the IPSW's URL")
	work := fl.String("work", "", "directory for the raw and prepared copies")
	piece := fl.Uint64("piece", 262144, "piece size")
	list := fl.Bool("list", false, "only list every cache file's size and slide mappings (headers only)")
	fl.Parse(args)
	if *remote == "" || *work == "" || (fl.NArg() == 0 && !*list) {
		return fmt.Errorf("usage: fwprep cachepiece-check -remote-ipsw URL -work DIR FILE...")
	}
	fw := firmwares[phoneDevice]
	if err := os.MkdirAll(*work, 0o755); err != nil {
		return err
	}
	src, err := openRemoteIPSW(*remote, fw.ipswSize)
	if err != nil {
		return err
	}
	defer src.report()
	archive, err := parseLocalIPSW(src, fw.ipswSize, fw.members())
	if err != nil {
		return err
	}
	sec, n, err := archive.section(fw.cryptexImage)
	if err != nil {
		return err
	}
	img, err := openImageSource(filepath.Join(*work, fw.cryptexImage), sec, n)
	if err != nil {
		return err
	}
	vol, err := img.reader()
	if err != nil {
		return err
	}
	copyOut := func(name string) (string, error) {
		path := filepath.Join(*work, name+".raw")
		if fi, err := os.Stat(path); err == nil && fi.Size() > 0 {
			return path, nil
		}
		e, err := vol.Lookup(iosCacheDir + "/" + name)
		if err != nil {
			return "", err
		}
		f, err := vol.OpenFileID(e.ID)
		if err != nil {
			return "", err
		}
		out, err := os.Create(path + ".part")
		if err != nil {
			return "", err
		}
		if _, err := io.Copy(out, io.NewSectionReader(f, 0, f.Size)); err != nil {
			out.Close()
			return "", err
		}
		if err := out.Close(); err != nil {
			return "", err
		}
		return path, os.Rename(path+".part", path)
	}
	if *list {
		dir, err := vol.Lookup(iosCacheDir)
		if err != nil {
			return err
		}
		ents, err := vol.ReadDirID(dir.ID)
		if err != nil {
			return err
		}
		for _, e := range ents {
			if !strings.HasPrefix(e.Name, "dyld_shared_cache_arm64e") || discardCacheFile(e.Name) {
				continue
			}
			f, err := vol.OpenFileID(e.ID)
			if err != nil {
				return err
			}
			n := min(int64(0x10000), f.Size)
			hdr := make([]byte, n)
			if _, err := f.ReadAt(hdr, 0); err != nil && err != io.EOF {
				return err
			}
			if !strings.HasPrefix(string(hdr[:7]), "dyld_v1") {
				fmt.Printf("%s %d not a cache\n", e.Name, f.Size)
				continue
			}
			sl, err := pieceMappings(hdr, uint64(f.Size), true)
			withInfo := 0
			for _, m := range sl {
				if m.sfsize != 0 {
					withInfo++
				}
			}
			fmt.Printf("%s %d slide-mappings %d err %v\n", e.Name, f.Size, withInfo, err)
		}
		return nil
	}
	mainRaw, err := copyOut("dyld_shared_cache_arm64e")
	if err != nil {
		return err
	}
	// selectCodePatches reads the UUID of dir/dyld_shared_cache_arm64e.
	pdir := filepath.Join(*work, "patchdir")
	os.MkdirAll(pdir, 0o755)
	os.Remove(filepath.Join(pdir, "dyld_shared_cache_arm64e"))
	if err := os.Symlink(mainRaw, filepath.Join(pdir, "dyld_shared_cache_arm64e")); err != nil {
		return err
	}
	selectCodePatches(pdir)
	mf, err := os.Open(mainRaw)
	if err != nil {
		return err
	}
	images, err := mainImages(mf)
	mf.Close()
	if err != nil {
		return err
	}
	fmt.Printf("main cache: %d images, %d active code patches\n", len(images), len(activePatches))
	bad := 0
	for _, name := range fl.Args() {
		raw, err := copyOut(name)
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		rawData, err := os.ReadFile(raw)
		if err != nil {
			return err
		}
		size := uint64(len(rawData))
		for _, o := range []Options{{}, {Ldar: true, NoPauth: true, NoLse2: true, SoftPacga: true}} {
			whole := filepath.Join(*work, name+".whole")
			if err := os.WriteFile(whole, rawData, 0o644); err != nil {
				return err
			}
			var scanned, tabled int
			if err := mapFile(whole, func(b []byte) error {
				if plain, err := plainMappings(b); err == nil {
					for _, m := range plain {
						if m.initp&4 != 0 {
							scanned += len(scanImageHeaders(b, m))
						}
					}
				}
				return nil
			}); err != nil {
				return err
			}
			if err := prepareCacheFile(whole, o, true); err != nil {
				return fmt.Errorf("%s: whole: %w", name, err)
			}
			want, err := os.ReadFile(whole)
			if err != nil {
				return err
			}
			rr := bytes.NewReader(rawData)
			meta, err := readPieceMeta(rr, size, images)
			if err != nil {
				return fmt.Errorf("%s: meta: %w", name, err)
			}
			for _, e := range meta.exec {
				tabled += e.images
			}
			diffPieces, diffBytes := 0, 0
			for lo := uint64(0); lo < size; lo += *piece {
				got, err := preparePiece(rr, meta, lo, min(lo+*piece, size), o)
				if err != nil {
					return fmt.Errorf("%s piece at %#x: %w", name, lo, err)
				}
				if !bytes.Equal(got, want[lo:lo+uint64(len(got))]) {
					diffPieces++
					for i := range got {
						if got[i] != want[lo+uint64(i)] {
							if diffBytes < 8 {
								fmt.Printf("  %s %+v: differs at %#x: piece %#x whole %#x\n", name, o, lo+uint64(i), got[i], want[lo+uint64(i)])
							}
							diffBytes++
						}
					}
				}
			}
			patched := 0
			for _, p := range activePatches {
				for _, m := range meta.plain {
					if p.cpuSubcache == "" && p.addr >= m.addr && p.addr < m.addr+m.size {
						patched++
					}
				}
			}
			fmt.Printf("%s %+v: %d bytes, %d pieces, slide mappings %d, code patches here %d, images scanned %d / from table %d, differing pieces %d, bytes %d\n",
				name, o, size, (size+*piece-1) / *piece, len(meta.slide), patched, scanned, tabled, diffPieces, diffBytes)
			if diffPieces > 0 || scanned != tabled {
				bad++
			}
			os.Remove(whole)
		}
	}
	if bad > 0 {
		return fmt.Errorf("%d checks differ", bad)
	}
	fmt.Println("cachepiece-check: every piece equals the whole-file preparation")
	return nil
}

// cacheFill: `fwprep cachefill -remote-ipsw URL -work DIR -socket PATH` (slice 3 of
// docs/lazy-cache-plan.md). Serves ikernel's lazycache (kernel/lazycache.cpp fetch_from_filler):
// each request "fill <name> <off> <len>\n" is answered "ok <len>\n" and bytes [off, off+len) of the
// prepared cache file <name>, made by preparePiece from the raw file read by range out of Apple's
// IPSW (no copy of the cache is kept), or "err <why>\n". Options are HostOptions(), as install's.
// Every request and the running totals go to stderr.
func cacheFill(args []string) error {
	fl := flag.NewFlagSet("cachefill", flag.ExitOnError)
	remote := fl.String("remote-ipsw", "", "the IPSW's URL")
	work := fl.String("work", "", "directory for the archive key and the main cache's header")
	sock := fl.String("socket", "", "unix socket to listen on (ikernel: <cache dir>/lazyfill.sock)")
	// For tests: a bad network on purpose. A thread waiting for a slow piece must still be suspendable (signals.cpp SIGBUS).
	slowEvery := fl.Int64("slow-every", 0, "test: answer every Nth request late (0: never)")
	slowFor := fl.Duration("slow-for", 2500*time.Millisecond, "test: how late")
	fl.Parse(args)
	if *remote == "" || *work == "" || *sock == "" {
		return fmt.Errorf("usage: fwprep cachefill -remote-ipsw URL -work DIR -socket PATH")
	}
	fw := firmwares[phoneDevice]
	if err := os.MkdirAll(filepath.Join(*work, "patchdir"), 0o755); err != nil {
		return err
	}
	src, err := openRemoteIPSW(*remote, fw.ipswSize)
	if err != nil {
		return err
	}
	archive, err := parseLocalIPSW(src, fw.ipswSize, fw.members())
	if err != nil {
		return err
	}
	sec, n, err := archive.section(fw.cryptexImage)
	if err != nil {
		return err
	}
	img, err := openImageSource(filepath.Join(*work, fw.cryptexImage), sec, n)
	if err != nil {
		return err
	}
	vol, err := img.reader()
	if err != nil {
		return err
	}
	open := func(name string) (*apfsFile, error) {
		e, err := vol.Lookup(iosCacheDir + "/" + name)
		if err != nil {
			return nil, err
		}
		f, err := vol.OpenFileID(e.ID)
		if err != nil {
			return nil, err
		}
		return &apfsFile{f, uint64(f.Size)}, nil
	}
	main, err := open("dyld_shared_cache_arm64e")
	if err != nil {
		return err
	}
	images, err := mainImages(main.r)
	if err != nil {
		return err
	}
	// selectCodePatches reads the UUID of dir/dyld_shared_cache_arm64e: the raw main file's header.
	hdr := make([]byte, 0x1000)
	if _, err := main.r.ReadAt(hdr, 0); err != nil && err != io.EOF {
		return err
	}
	pdir := filepath.Join(*work, "patchdir")
	if err := os.WriteFile(filepath.Join(pdir, "dyld_shared_cache_arm64e"), hdr, 0o644); err != nil {
		return err
	}
	selectCodePatches(pdir)
	o := HostOptions()
	fmt.Fprintf(os.Stderr, "cachefill: %d images, %d code patches, options %+v\n", len(images), len(activePatches), o)

	var mu sync.Mutex
	files := map[string]*pieceFile{}
	get := func(name string) (*pieceFile, error) {
		mu.Lock()
		defer mu.Unlock()
		if pf := files[name]; pf != nil {
			return pf, nil
		}
		f, err := open(name)
		if err != nil {
			return nil, err
		}
		meta, err := readPieceMeta(f.r, f.size, images)
		if err != nil {
			return nil, err
		}
		pf := &pieceFile{f, meta}
		files[name] = pf
		return pf, nil
	}
	os.Remove(*sock)
	ln, err := net.Listen("unix", *sock)
	if err != nil {
		return err
	}
	os.Chmod(*sock, 0o777)
	fmt.Fprintf(os.Stderr, "cachefill: listening on %s\n", *sock)
	var asked, served, servedBytes atomic.Int64
	start := time.Now()
	for {
		c, err := ln.Accept()
		if err != nil {
			return err
		}
		go func() {
			defer c.Close()
			line, err := bufio.NewReader(c).ReadString('\n')
			if err != nil {
				return
			}
			var name string
			var off, ln uint64
			t0 := time.Now()
			answer := func(err error) {
				fmt.Fprintf(c, "err %v\n", err)
				fmt.Fprintf(os.Stderr, "cachefill: %q: %v\n", strings.TrimSpace(line), err)
			}
			if _, err := fmt.Sscanf(line, "fill %s %d %d\n", &name, &off, &ln); err != nil {
				answer(fmt.Errorf("bad request: %w", err))
				return
			}
			if !strings.HasPrefix(name, "dyld_shared_cache_arm64e") || strings.ContainsAny(name, "/\\") || ln == 0 || ln > 64<<20 {
				answer(fmt.Errorf("bad request"))
				return
			}
			if *slowEvery > 0 && asked.Add(1)%*slowEvery == 0 {
				time.Sleep(*slowFor)
			}
			pf, err := get(name)
			if err != nil {
				answer(err)
				return
			}
			if off >= pf.f.size || ln > pf.f.size-off {
				answer(fmt.Errorf("out of range (size %d)", pf.f.size))
				return
			}
			b, err := preparePiece(pf.f.r, pf.meta, off, off+ln, o)
			if err == nil && uint64(len(b)) != ln {
				err = fmt.Errorf("prepared %d bytes", len(b))
			}
			if err != nil {
				answer(err)
				return
			}
			fmt.Fprintf(c, "ok %d\n", ln)
			if _, err := c.Write(b); err != nil {
				fmt.Fprintf(os.Stderr, "cachefill: %s %d: write: %v\n", name, off, err)
				return
			}
			k, sb := served.Add(1), servedBytes.Add(int64(ln))
			fmt.Fprintf(os.Stderr, "cachefill: %s %d+%d in %d ms\n", name, off, ln, time.Since(t0).Milliseconds())
			if k%100 == 0 {
				fmt.Fprintf(os.Stderr, "cachefill: %d pieces, %d MiB served in %s; IPSW %d requests, %d MiB fetched\n",
					k, sb>>20, time.Since(start).Round(time.Second), src.reqs.Load(), src.bytes.Load()>>20)
			}
		}()
	}
}

type apfsFile struct {
	r    io.ReaderAt
	size uint64
}

type pieceFile struct {
	f    *apfsFile
	meta *pieceMeta
}
