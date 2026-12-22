// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	apfs "github.com/blacktop/go-apfs"
	"golang.org/x/sys/unix"
)

func TestPhoneLists(t *testing.T) {
	if p := phoneListProblems(); len(p) > 0 {
		t.Errorf("%d bad lines, first %q", len(p), p[0])
	}
	runs, err := phonePieces()
	if err != nil || len(runs) < 1000 {
		t.Fatalf("pieces: %d runs, %v", len(runs), err)
	}
	for _, r := range runs {
		if !cacheFileName.MatchString(r.name) || r.to < r.from || r.to/8 != r.from/8 {
			t.Fatalf("bad run %+v", r)
		}
	}
	l := newPhoneList([]string{"zh-Hans-CN"})
	if len(l.holes) == 0 {
		t.Error("no holed files")
	}
	for p := range l.holes {
		if !l.files[p] {
			t.Errorf("holed file %s is not on the keep list", p)
		}
		if got := l.options("s").lazy(p); got != "h s" {
			t.Errorf("holed file %s: %q", p, got)
		}
	}
	if r := parseRuns("x", "0-5,7"); len(r) != 2 || r[0].to != 5 || r[1].from != 7 {
		t.Errorf("runs %+v", r)
	}
	for _, c := range []struct {
		vol, rel          string
		folder            bool // rel is a folder, wanted or not
		contents, wantDir bool
	}{
		{"s", "sbin/launchd", false, true, false},
		{"s", "System/Library/xpc/launchd.plist", false, true, false},
		{"s", "System/Library/CoreServices/SystemVersion.plist", false, true, false},
		{"s", "Applications/CheckerBoard.app/CheckerBoard", false, true, false},
		{"s", "private/var/staged_system_apps/MobileSafari.app/MobileSafari", false, true, false},
		{"s", "private/var/staged_system_apps/Maps.app/Maps", false, false, false},
		{"s", "System/Library/Nothing/x.appex/Info.plist", false, true, false},
		{"s", "private/var/staged_system_apps", true, false, true},
		{"s", "private/var/staged_system_apps/UnityPosterApp.app", true, false, false},
		{"s", "private/var/db", true, false, true},
		{"s", "System/Library/Frameworks/IOKit.framework/Versions/A/Resources", true, false, true},
		{"s", "System/Library/Frameworks/IOKit.framework/Versions/A/Resources/Info.plist", false, false, false},
		{"s", "System/Library/Nothing", true, false, false},
		{"s", "System/Library/CoreServices/x.bundle/en.lproj", true, false, true},
		{"s", "System/Library/CoreServices/x.bundle/en_GB.lproj", true, false, false},
		{"s", "System/Library/CoreServices/x.bundle/zh-Hans.lproj", true, false, true},
		{"s", "System/Library/CoreServices/x.bundle/zh_CN.lproj", true, false, false},
	} {
		if c.folder {
			if got := l.folder(c.vol, c.rel); got != c.wantDir {
				t.Errorf("folder %s: %v", c.rel, got)
			}
		} else if got := l.contents(c.vol, c.rel); got != c.contents {
			t.Errorf("contents %s: %v", c.rel, got)
		}
	}
}

func TestPieceOrders(t *testing.T) {
	hot := map[uint64]bool{0: true, 1: true, 2: true, 3: true, 5: true, 8: true, 9: true}
	// 0-3 fetched, one piece; 4 5 differ, 6-7 one; 8-9 and 10-11 one each; 12-13 one and 14 alone at the file's end
	if got := string(pieceOrders(15, hot)); got != "222200111111110" {
		t.Errorf("orders %q", got)
	}
	if got := string(pieceOrders(1, nil)); got != "0" {
		t.Errorf("one piece: %q", got)
	}
}

// A placeholder has the file's size and says where its contents are; it does not become the first name of its inode, whose
// other name is wanted whole.
func TestLazyPlaceholder(t *testing.T) {
	root := t.TempDir()
	if err := unix.Setxattr(root, "user.test", []byte("1"), 0); err != nil {
		t.Skipf("no user attributes here: %v", err)
	}
	v := testVolume{files: map[uint64]*apfs.File{7: {Size: 4096, Mode: 0o644}}}
	e := &extractor{}
	path := filepath.Join(root, "a")
	if err := e.unpack(v, make([]byte, 1024), fileJob{7, path, "a", &fileTarget{path: path}, "s 7"}); err != nil {
		t.Fatal(err)
	}
	st, err := os.Stat(path)
	if err != nil || st.Size() != 4096 || st.Sys().(*syscall.Stat_t).Blocks != 0 {
		t.Fatalf("placeholder: %v %+v", err, st)
	}
	b := make([]byte, 64)
	n, err := unix.Getxattr(path, lazyAttr, b)
	if err != nil || string(b[:n]) != "s 7" {
		t.Fatalf("mark %q %v", b[:max(n, 0)], err)
	}
}

// The socket's path may be longer than an address holds.
func TestListenInLongPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), strings.Repeat("d", 100), strings.Repeat("e", 100))
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	ln, err := listenIn(dir)
	if err != nil {
		t.Fatal(err)
	}
	f := newFiller("http://127.0.0.1:1/none", t.TempDir())
	done := make(chan error)
	go func() { done <- f.serve(ln) }()
	d, err := os.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer d.Close()
	c, err := net.Dial("unix", fmt.Sprintf("/proc/self/fd/%d/%s", d.Fd(), fillerSocket))
	if err != nil {
		t.Fatal(err)
	}
	fmt.Fprintf(c, "nonsense\n")
	got, _ := io.ReadAll(c)
	if !strings.HasPrefix(string(got), "err ") {
		t.Errorf("answer %q", got)
	}
	ln.Close()
	if err := <-done; err != nil {
		t.Error(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, fillerSocket)); !os.IsNotExist(err) {
		t.Errorf("socket left: %v", err)
	}
}
