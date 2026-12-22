// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/blacktop/go-plist"
)

// iDroid's own tests check its pruning on small made-up tables: they run without the trim.
func TestMain(m *testing.M) {
	justSafariEnabled = false
	os.Exit(m.Run())
}

// The trim keeps listed processes (by program file name, label start or an extension's
// executable), the core labels and iDroid's jobs, and removes everything else in the two job tables.
func TestJustSafariTrim(t *testing.T) {
	justSafariEnabled = true
	defer func() { justSafariEnabled = false }()
	root := t.TempDir()
	appex := "/System/Library/ExtensionKit/Extensions/WebContentExtension.appex"
	if err := os.MkdirAll(filepath.Join(root, "System/Library/xpc"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, appex), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := writePlist(filepath.Join(root, appex, "Info.plist"), map[string]any{"CFBundleExecutable": "com.apple.WebKit.WebContent"}); err != nil {
		t.Fatal(err)
	}
	doc := map[string]any{
		"LaunchDaemons": map[string]any{
			"/S/L/LD/a.plist": map[string]any{"Label": "com.apple.akd", "ProgramArguments": []any{"/usr/libexec/akd"}},
			"/S/L/LD/b.plist": map[string]any{"Label": "com.apple.weatherd", "Program": "/usr/libexec/weatherd"},
			"/S/L/LD/c.plist": map[string]any{"Label": "com.apple.SpringBoard", "Program": "/System/Library/CoreServices/SpringBoard.app/SpringBoard"},
			"/S/L/LD/d.plist": map[string]any{"Label": "dev.idroid.dns", "Program": "/usr/libexec/idroid-dns"},
		},
		"AppExtensions": map[string]any{
			appex: map[string]any{},
			"/System/Library/ExtensionKit/Extensions/Widgets.appex": map[string]any{},
		},
		"SystemLibraryTreeState": map[string]any{"x": "y"},
	}
	justSafariTrim(root, doc)
	lds := doc["LaunchDaemons"].(map[string]any)
	apx := doc["AppExtensions"].(map[string]any)
	for key, want := range map[string]bool{"/S/L/LD/a.plist": true, "/S/L/LD/b.plist": false, "/S/L/LD/c.plist": true, "/S/L/LD/d.plist": true} {
		if _, ok := lds[key]; ok != want {
			t.Errorf("%s kept=%v, want %v", key, ok, want)
		}
	}
	if _, ok := apx[appex]; !ok {
		t.Error("WebContent extension removed (should match by its executable)")
	}
	if _, ok := apx["/System/Library/ExtensionKit/Extensions/Widgets.appex"]; ok {
		t.Error("unlisted extension kept")
	}
	if doc["SystemLibraryTreeState"] == nil {
		t.Error("SystemLibraryTreeState touched")
	}
	report, err := os.ReadFile(filepath.Join(root, "System/Library/xpc/.launchd.justsafari"))
	if err != nil || !strings.HasPrefix(string(report), "just-safari: removed 2 kept 4") {
		t.Errorf("report = %q (%v)", strings.SplitN(string(report), "\n", 2)[0], err)
	}
	var _ = plist.BinaryFormat
}

// The CheckerBoard edit on a made-up binary with 24B156's bytes at the places it checks (or on a real
// one: JS_CB_BINARY=path): Safari's identifier, -dimDisplay returning at once, mode kept, twice is fine.
func TestCheckerBoardOpensSafariAndStaysOn(t *testing.T) {
	le := binary.LittleEndian
	b := make([]byte, cbCFString+64)
	copy(b[cbOldString:], "com.apple.Diagnostics\x00")
	le.PutUint64(b[cbCFString+16:], uint64(2)<<51|cbOldString)
	le.PutUint64(b[cbCFString+24:], 21)
	le.PutUint32(b[20:], 0x2d28)
	le.PutUint32(b[cbDimDisplay:], cbPacibsp)
	le.PutUint32(b[cbExitPop:], cbExitApple[0])
	le.PutUint32(b[cbExitLaunch:], cbExitApple[1])
	le.PutUint32(b[cbExitLaunch+4:], cbExitApple[2])
	if p := os.Getenv("JS_CB_BINARY"); p != "" {
		var err error
		if b, err = os.ReadFile(p); err != nil {
			t.Fatal(err)
		}
	}
	root := t.TempDir()
	path := filepath.Join(root, cbBinary)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := justSafariCheckerBoardOpensSafari(root); err != nil {
			t.Fatal(err)
		}
	}
	got, err := os.ReadFile(path)
	if err != nil || len(got) != len(b) {
		t.Fatal(err, len(got), len(b))
	}
	st, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	diff := 0
	for i := range got {
		if got[i] != b[i] {
			diff++
		}
	}
	t.Logf("%d bytes differ", diff)
	if string(got[cbNewString:cbNewString+len(cbSafariIdent)]) != cbSafariIdent || le.Uint64(got[cbCFString+24:]) != 22 ||
		le.Uint32(got[cbDimDisplay:]) != cbRet || le.Uint32(got[cbExitPop:]) != cbExitOurs[0] ||
		le.Uint32(got[cbExitLaunch:]) != cbExitOurs[1] || le.Uint32(got[cbExitLaunch+4:]) != cbExitOurs[2] || st.Mode().Perm() != 0o755 {
		t.Fatalf("not patched as expected (mode %v)", st.Mode())
	}
}

// Every shell-only name must be on the list (a typo would silently keep the daemon); only a diagnostics
// root loses names, and JUSTSAFARI_DROP takes off only what it names.
func TestJustSafariKeepForDiagnostics(t *testing.T) {
	all := justSafariKeep()
	for _, k := range justSafariShellOnly {
		if !slices.Contains(all, k) {
			t.Errorf("%q is not on the keep list", k)
		}
	}
	root := t.TempDir()
	if got := justSafariKeepFor(root); !slices.Equal(got, all) {
		t.Error("a Home Screen root lost names")
	}
	path := filepath.Join(root, osEnvironmentPath)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("diagnostics\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if !justSafariHit(justSafariKeepFor(root), "nanoregistryd") {
		t.Error("nanoregistryd dropped without being asked")
	}
	t.Setenv("JUSTSAFARI_DROP", "identityservice,nanoregistryd")
	keep := justSafariKeepFor(root)
	if justSafariHit(keep, "com.apple.identityservicesd", "identityservicesd") || justSafariHit(keep, "com.apple.nanoregistryd", "nanoregistryd") {
		t.Error("identityservicesd or nanoregistryd still kept")
	}
	for _, x := range []string{"locationd", "checkerboardd", "trustd", "nsurlsessiond", "cameracaptured", "mediaplaybackd"} {
		if !justSafariHit(keep, x) {
			t.Errorf("%s not kept", x)
		}
	}
}
