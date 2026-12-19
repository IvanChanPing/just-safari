// SPDX-License-Identifier: GPL-3.0-or-later

package aea

import (
	"archive/zip"
	"fmt"
	"io"
	"os"
	"testing"
)

// TestSegmentInfo prints the segment layout of an AEA archive stored in an IPSW (AEA_IPSW, AEA_MEMBER):
// how big a segment and a cluster are, which sets how much a partial download must fetch around each
// file it needs. Just Safari's measurement run uses it; without the two variables it is skipped.
func TestSegmentInfo(t *testing.T) {
	ipsw, member := os.Getenv("AEA_IPSW"), os.Getenv("AEA_MEMBER")
	if ipsw == "" || member == "" {
		t.Skip("AEA_IPSW and AEA_MEMBER not set")
	}
	zr, err := zip.OpenReader(ipsw)
	if err != nil {
		t.Fatal(err)
	}
	defer zr.Close()
	fh, err := os.Open(ipsw)
	if err != nil {
		t.Fatal(err)
	}
	defer fh.Close()
	for _, f := range zr.File {
		if f.Name != member {
			continue
		}
		off, err := f.DataOffset()
		if err != nil {
			t.Fatal(err)
		}
		src := io.NewSectionReader(fh, off, int64(f.CompressedSize64))
		md, err := ReadMetadata(src, src.Size())
		if err != nil {
			t.Fatal(err)
		}
		keys, err := md.GetPrivateKey(nil) // a map (aea.go GetPrivateKey), as image.go archiveKey reads it
		if err != nil || len(keys) == 0 {
			t.Fatalf("private key: %v", err)
		}
		var key []byte
		for _, pem := range keys {
			if key, err = md.SymmetricKey(pem); err != nil {
				t.Fatal(err)
			}
			break
		}
		_, root, _, dataStart, err := readPrologue(src, src.Size(), key)
		if err != nil {
			t.Fatal(err)
		}
		seg, per := uint64(root.SegmentSize), uint64(root.SegmentsPerCluster)
		fmt.Printf("AEA %s: at IPSW offset %d, archive %d bytes, unpacked %d bytes, segment %d bytes, %d segments/cluster (cluster %d bytes, %d clusters), data from %d\n",
			member, off, src.Size(), root.FileSize, seg, per, seg*per, (root.FileSize+seg*per-1)/(seg*per), dataStart)
		return
	}
	t.Fatalf("%s not in %s", member, ipsw)
}
