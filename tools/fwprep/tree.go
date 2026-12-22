// SPDX-License-Identifier: GPL-3.0-or-later

package main

// fwprep tree -remote-ipsw URL -work DIR OUT: every entry of the System volume, the OS cryptex and the App cryptex of
// Apple's IPSW, read in place by range: "volume<TAB>type<TAB>size<TAB>inode<TAB>path" (type d, f or l). What the phone
// install's lists (phonelist.go) are made and checked with, without installing 16 GB first.

import (
	"bufio"
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/blacktop/go-apfs/types"
)

func treeCmd(args []string) error {
	fl := flag.NewFlagSet("tree", flag.ExitOnError)
	remote := fl.String("remote-ipsw", "", "the IPSW's URL")
	work := fl.String("work", "", "directory for the archive keys")
	fl.Parse(args)
	if *remote == "" || *work == "" || fl.NArg() != 1 {
		return fmt.Errorf("usage: fwprep tree -remote-ipsw URL -work DIR OUT")
	}
	fw := firmwares[phoneDevice]
	if err := os.MkdirAll(*work, 0o755); err != nil {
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
	out, err := os.Create(fl.Arg(0))
	if err != nil {
		return err
	}
	defer out.Close()
	w := bufio.NewWriter(out)
	for _, v := range []struct{ name, member string }{{"system", fw.systemImage}, {"cryptex", fw.cryptexImage}, {"app", fw.appCryptexImage}} {
		start := time.Now()
		img, err := openRemoteMember(archive, *work, v.member)
		if err != nil {
			return fmt.Errorf("%s: %w", v.name, err)
		}
		r, err := img.reader()
		if err != nil {
			return err
		}
		top, err := r.Lookup("")
		if err != nil {
			return err
		}
		n := 0
		var walk func(id uint64, rel string) error
		walk = func(id uint64, rel string) error {
			entries, err := r.ReadDirID(id)
			if err != nil {
				return fmt.Errorf("%s: %w", rel, err)
			}
			for _, e := range entries {
				p := e.Name
				if rel != "" {
					p = rel + "/" + e.Name
				}
				kind, size := "?", int64(0)
				switch e.Type {
				case uint16(types.DT_DIR):
					kind = "d"
				case uint16(types.DT_LNK):
					kind = "l"
				case uint16(types.DT_REG):
					kind = "f"
					f, err := r.OpenFileID(e.ID)
					if err != nil {
						return fmt.Errorf("%s: %w", p, err)
					}
					size = f.Size
				}
				n++
				fmt.Fprintf(w, "%s\t%s\t%d\t%d\t%s\n", v.name, kind, size, e.ID, p)
				if kind == "d" {
					if err := walk(e.ID, p); err != nil {
						return err
					}
				}
			}
			return nil
		}
		if err := walk(top.ID, ""); err != nil {
			return err
		}
		img.Close()
		fmt.Fprintf(os.Stderr, "tree: %s: %d entries in %s\n", v.name, n, time.Since(start).Round(time.Second))
		src.report()
	}
	return w.Flush()
}

// openRemoteMember opens one image of a remote IPSW: the large AEA members are stored and read in place; the App cryptex
// is compressed in the zip, so it is unpacked into dir (16 MiB) first, as install does for a local IPSW.
func openRemoteMember(archive *localIPSW, dir, member string) (*image, error) {
	path := filepath.Join(dir, member)
	if !archive.isStored(member) {
		tmp := path + ".local"
		if err := archive.extractFile(member, tmp); err != nil {
			return nil, err
		}
		im, err := openImage(tmp)
		os.Remove(tmp)
		return im, err
	}
	r, size, err := archive.section(member)
	if err != nil {
		return nil, err
	}
	return openImageSource(path, r, size)
}
