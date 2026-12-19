// SPDX-License-Identifier: GPL-3.0-or-later

package main

import (
	"os"
	"path/filepath"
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
