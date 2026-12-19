// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Just Safari: after the usual prune, every launchd job and app extension whose label, program
// or (for an .appex) executable does not start with a name in just-safari-keep.txt is removed
// from the job cache, so iOS starts only what Safari was seen to use. The list is the processes
// that ran when real iOS Safari loaded apple.com (CI runs 50418455482 and 50423605021 in
// IvanChanPing/iosmaps-rea-macos, removing 1206 of 1385 entries). launchdCoreKeepLabels and
// iDroid's own dev.idroid.* jobs always stay. Only LaunchDaemons and AppExtensions are touched:
// trimming SystemLibraryTreeState or Symlinks stopped iOS booting (run 50395446658).
// What was removed and kept is written to System/Library/xpc/.launchd.justsafari.

import (
	_ "embed"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"

	"github.com/blacktop/go-plist"
)

//go:embed just-safari-keep.txt
var justSafariKeepText string

func justSafariKeep() []string {
	var out []string
	for _, l := range strings.Split(justSafariKeepText, "\n") {
		l = strings.TrimSpace(l)
		if l != "" && !strings.HasPrefix(l, "#") {
			out = append(out, l)
		}
	}
	return out
}

// appexExecutable is an extension's CFBundleExecutable: extensions are keyed by their bundle
// folder (WebContentExtension.appex) but run as their executable (com.apple.WebKit.WebContent).
// System extensions may be in the OS cryptex.
func appexExecutable(root, key string) string {
	for _, base := range []string{root, filepath.Join(root, "private/preboot/Cryptexes/OS")} {
		raw, err := os.ReadFile(filepath.Join(base, strings.TrimPrefix(key, "/"), "Info.plist"))
		if err != nil {
			continue
		}
		var info struct{ CFBundleExecutable string }
		if _, err := plist.Unmarshal(raw, &info); err == nil {
			return info.CFBundleExecutable
		}
	}
	return ""
}

// justSafariEnabled is off only in iDroid's own tests (justsafari_test.go), whose small made-up
// job tables are not a firmware's: the trim would empty them.
var justSafariEnabled = true

func justSafariTrim(root string, doc map[string]any) {
	keep := justSafariKeep()
	if !justSafariEnabled || len(keep) == 0 {
		return
	}
	var report []string
	removed, kept := 0, 0
	for _, sec := range []string{"LaunchDaemons", "AppExtensions"} {
		tab, ok := doc[sec].(map[string]any)
		if !ok {
			continue
		}
		for key, raw := range tab {
			job, _ := raw.(map[string]any)
			label, _ := job["Label"].(string)
			prog, _ := job["Program"].(string)
			if prog == "" {
				if args, ok := job["ProgramArguments"].([]any); ok && len(args) > 0 {
					prog, _ = args[0].(string)
				}
			}
			base := filepath.Base(prog)
			if prog == "" {
				base = filepath.Base(strings.TrimSuffix(key, "/"))
			}
			exe := ""
			if strings.HasSuffix(key, ".appex") {
				exe = appexExecutable(root, key)
			}
			state := "kept"
			if launchdCoreKeepLabels[label] || strings.HasPrefix(label, "dev.idroid.") || strings.HasPrefix(filepath.Base(key), "dev.idroid.") {
				state = "core"
			} else if !justSafariHit(keep, label, base, prog, key, exe) {
				state = "REMOVED"
				delete(tab, key)
				removed++
			}
			if state != "REMOVED" {
				kept++
			}
			report = append(report, fmt.Sprintf("%s\t%s\t%s\t%s\t%s\t%s", sec, state, label, base, key, exe))
		}
	}
	sort.Strings(report)
	report = append([]string{fmt.Sprintf("just-safari: removed %d kept %d", removed, kept)}, report...)
	_ = writeFileAtomic(filepath.Join(root, "System/Library/xpc/.launchd.justsafari"), []byte(strings.Join(report, "\n")+"\n"))
}

// justSafariHit: the list's names are process names (at most 15 characters, as Linux keeps
// them), so each matches as the start of the label, program, its file name, key or executable.
func justSafariHit(keep []string, xs ...string) bool {
	for _, x := range xs {
		if x == "" {
			continue
		}
		for _, k := range keep {
			if strings.HasPrefix(x, k) {
				return true
			}
		}
	}
	return false
}
