// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"bytes"
	"crypto/sha256"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"

	apfs "github.com/blacktop/go-apfs"
)

const packedMarker = ".safari-packed-v1"
const cacheMain = "dyld_shared_cache_arm64e"

// One ordered OS cryptex extraction. Keep the primary file intact for dyld.
// Hold the CPU patch targets until saveRestoreFiles verifies them together.
// Every other library is compressed and compared before the next is opened.
type safariStream struct {
	helper    string
	host      Options
	sample    func(string)
	selected  bool
	overlays  bool
	processed int
	pending   []string
}

const safariSubcaches = 81 // Pinned phone layout, ARM64 run 50643472206.

// Sorting applies only to the cache directory. One extraction worker consumes
// the ordered entries so the UUID controls patch selection even on retries.
func (s *safariStream) options(root, dir string) extractOptions {
	cache := filepath.Join(root, dir)
	filter := installEntries(false, dir)
	targets := make(map[string]bool)
	for _, p := range codePatches {
		if p.cpuSubcache != "" {
			targets[cacheMain+p.cpuSubcache] = true
		}
	}
	order := func(name string) int {
		if name == cacheMain {
			return 0
		}
		if targets[name] {
			return 1
		}
		return 2
	}
	return extractOptions{
		serial: true,
		filter: func(rel string, entries []apfs.Entry) []apfs.Entry {
			entries = filter(rel, entries)
			if rel == dir {
				slices.SortStableFunc(entries, func(a, b apfs.Entry) int {
					return order(a.Name) - order(b.Name)
				})
			}
			return entries
		},
		afterWrite: func(path string) error {
			name := filepath.Base(path)
			if filepath.Dir(path) != cache || !cacheFileName.MatchString(name) {
				return nil
			}
			if name == cacheMain {
				data, err := os.ReadFile(path)
				if err != nil {
					return err
				}
				if len(data) < 0x68 || fmt.Sprintf("%x", data[0x58:0x68]) != phoneCacheUUID {
					return fmt.Errorf("unexpected Safari cache identity")
				}
				selectCodePatches(cache)
				s.selected = true
				return prepareCacheFile(path, s.host, true)
			}
			if !s.selected || !filepath.IsAbs(s.helper) {
				return fmt.Errorf("Safari cache preparation is incomplete")
			}
			if err := prepareCacheFile(path, s.host, true); err != nil {
				return err
			}
			if !targets[name] {
				if !s.overlays {
					return fmt.Errorf("missing Safari CPU patch targets")
				}
				return s.pack(path)
			}
			s.pending = append(s.pending, path)
			if len(s.pending) == len(targets) {
				if err := saveRestoreFiles(cache); err != nil {
					return err
				}
				s.overlays = true
				for _, held := range s.pending {
					if err := s.pack(held); err != nil {
						return err
					}
				}
				s.pending = nil
			}
			return nil
		},
	}
}

// Both preflight and installation return a single line to FirmwareInstall.
// Output captures bounded stderr on failure. Never include a message body
// from the network or silently accept a failed comparison.
func runSafariPack(helper, source, archive string) error {
	cmd := exec.Command(helper, source, archive)
	if _, err := cmd.Output(); err != nil {
		if exit, ok := err.(*exec.ExitError); ok {
			detail := strings.Join(strings.Fields(string(exit.Stderr)), " ")
			if detail != "" {
				return fmt.Errorf("%s: %.320s (%w)", filepath.Base(source), detail, err)
			}
		}
		return fmt.Errorf("%s: %w", filepath.Base(source), err)
	}
	return nil
}

// Exercise the signed helper on its own multi-frame executable before any
// Apple request. Only the disposable probe is removed, never cached ranges.
func checkSafariPack(helper, firmware string) error {
	dir, err := os.MkdirTemp(firmware, "pack-check-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	return runSafariPack(helper, helper, filepath.Join(dir, "check.map"))
}

// The helper verifies every decoded frame before it publishes the archive.
// CI samples this high-water point with writes stopped and both files present.
func (s *safariStream) pack(path string) error {
	fmt.Printf("packing %d %d\n", s.processed+1, safariSubcaches)
	if err := runSafariPack(s.helper, path, path+".map"); err != nil {
		return fmt.Errorf("verify %w", err)
	}
	s.sample(fmt.Sprintf("pack-%d", s.processed+1))
	if err := retainSafariHeader(path); err != nil {
		return err
	}
	s.processed++
	return nil
}

// Publish only after all workers joined. HostOptions already enabled the
// per-core rewrite in prepareCacheFile. Match the loader's version stamps
// without asking patchCache to read shortened headers a second time.
func (s *safariStream) finish(root, dir string) error {
	if !s.selected || !s.overlays || s.processed != safariSubcaches {
		return fmt.Errorf("incomplete Safari cache, verified %d files", s.processed)
	}
	stamps := filepath.Join(root, "System/Library/Caches/idroid")
	if err := os.MkdirAll(stamps, 0o755); err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(stamps, "cache-patches.version"), []byte(phoneCachePatchVersion)); err != nil {
		return err
	}
	if s.host.SoftPacga {
		if err := writeFileAtomic(filepath.Join(stamps, "soft-pacga.version"), []byte(softPacgaVersion)); err != nil {
			return err
		}
	}
	stamp, err := safariOverlayStamp(dir)
	if err != nil {
		return err
	}
	if err := writeFileAtomic(filepath.Join(dir, packedMarker), stamp); err != nil {
		return err
	}
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// Keep the original inode, mode and attributes. The loader reads the mapping
// table from this header and obtains all mapped bytes from the verified archive.
func retainSafariHeader(path string) error {
	const header = 16384
	f, err := os.OpenFile(path, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		return err
	}
	var b [header]byte
	if _, err := io.ReadFull(f, b[:]); err != nil {
		return err
	}
	table, count, err := mappingTable(b[:], 0x10, 0x14, 32)
	if err != nil || count == 0 || string(b[:7]) != "dyld_v1" {
		return fmt.Errorf("invalid Safari cache header %s", filepath.Base(path))
	}
	end := uint64(0)
	for i := uint32(0); i < count; i++ {
		p := b[table+i*32:]
		addr, size, offset := le.Uint64(p), le.Uint64(p[8:]), le.Uint64(p[16:])
		if size == 0 || (addr|size|offset)%header != 0 || offset < end ||
			offset > uint64(info.Size()) || size > uint64(info.Size())-offset {
			return fmt.Errorf("invalid Safari mapping %d in %s", i, filepath.Base(path))
		}
		end = offset + size
	}
	if err := f.Truncate(header); err != nil {
		return err
	}
	return f.Sync()
}

// Match the pinned CPU preparation across launches. Never regenerate overlays
// from truncated files or apply a different patch version to those headers.
func safariOverlayStamp(dir string) ([]byte, error) {
	h := sha256.New()
	// Preserve the stamp bytes including the versions' own line endings.
	fmt.Fprintf(h, "%s %s %s\n", packedMarker, phoneCachePatchVersion, softPacgaVersion)
	for _, name := range []string{cacheMain, cpuFile, cpuAppsFile, alwaysFile} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			return nil, err
		}
		if name == cacheMain && (len(data) < 0x68 || fmt.Sprintf("%x", data[0x58:0x68]) != phoneCacheUUID) {
			return nil, fmt.Errorf("unexpected Safari cache identity")
		}
		fmt.Fprintf(h, "%s %x\n", name, sha256.Sum256(data))
	}
	return h.Sum(nil), nil
}

func packedSafari(dir string) (bool, error) {
	marker, err := os.ReadFile(filepath.Join(dir, packedMarker))
	if os.IsNotExist(err) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	expected, err := safariOverlayStamp(dir)
	if err != nil {
		return false, err
	}
	if !bytes.Equal(marker, expected) {
		return false, fmt.Errorf("Safari cache preparation changed, reinstall the supporting files")
	}
	return true, nil
}
