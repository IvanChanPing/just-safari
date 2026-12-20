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
)

const packedMarker = ".safari-packed-v1"
const cacheMain = "dyld_shared_cache_arm64e"

// Compact only a new, unpublished phone root. CPU overlays must be checked
// against the full prepared files first. The installer publishes completion
// only after all compressed frames compare equal and the directory is synced.
func packSafari(root, dir, helper string) error {
	if !filepath.IsAbs(helper) {
		return fmt.Errorf("absolute Safari packer path required")
	}
	if err := refreshCachePatches(root); err != nil {
		return err
	}
	if err := refreshSoftPacga(root, pacgaByCore); err != nil {
		return err
	}
	if err := saveCPUOverlay(dir); err != nil {
		return err
	}
	stamp, err := safariOverlayStamp(dir)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var files []string
	for _, e := range entries {
		if e.Name() != cacheMain && cacheFileName.MatchString(e.Name()) {
			if !e.Type().IsRegular() {
				return fmt.Errorf("invalid subcache %s", e.Name())
			}
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	// The pinned 24B156 inventory in ARM64 run 50641018151 has 81
	// secondary files. Never mark a partial extraction as bootable.
	if len(files) != 81 {
		return fmt.Errorf("unexpected Safari subcache count %d", len(files))
	}
	for i, path := range files {
		fmt.Printf("packing %d %d\n", i+1, len(files))
		cmd := exec.Command(helper, path, path+".map")
		cmd.Stderr = os.Stderr
		if err := cmd.Run(); err != nil {
			return fmt.Errorf("verify %s: %w", filepath.Base(path), err)
		}
		if err := retainSafariHeader(path); err != nil {
			return err
		}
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
