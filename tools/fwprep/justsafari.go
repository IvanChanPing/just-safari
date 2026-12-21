// SPDX-License-Identifier: GPL-3.0-or-later

package main

// Just Safari: after the usual prune, every launchd job and app extension whose label, program
// or (for an .appex) executable does not start with a name in the keep list (justsafari_keep.go) is removed
// from the job cache, so iOS starts only what Safari was seen to use. The list is the processes
// that ran when real iOS Safari loaded apple.com (CI runs 50418455482 and 50423605021 in
// IvanChanPing/iosmaps-rea-macos, removing 1206 of 1385 entries). launchdCoreKeepLabels and
// iDroid's own dev.idroid.* jobs always stay. Only LaunchDaemons and AppExtensions are touched:
// trimming SystemLibraryTreeState or Symlinks stopped iOS booting (run 50395446658).
// What was removed and kept is written to System/Library/xpc/.launchd.justsafari.

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"

	"github.com/blacktop/go-plist"
)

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

// osEnvironmentPath: the root's boot environment, the value ikernel answers for sysctl
// hw.osenvironment (kernel/bsd_sysctl.cpp). "diagnostics" makes launchd start CheckerBoard
// instead of SpringBoard: in the 24B156 launchd.plist com.apple.SpringBoard is
// LimitLoadFromHardware osenvironment [device-recovery, diagnostics] and com.apple.checkerboard
// LimitLoadToHardware [diagnostics]. No Home Screen (lazy-boot run 50817604109).
const osEnvironmentPath = "System/Library/Caches/idroid/osenvironment"

func justSafariDiagnostics(root string) bool {
	b, err := os.ReadFile(filepath.Join(root, osEnvironmentPath))
	return err == nil && strings.TrimSpace(string(b)) == "diagnostics"
}

// justSafariShellOnly: keep-list names only the Home Screen needs. Under CheckerBoard nothing shows
// widgets, the wallpaper or Live Activities, yet run 50817604109 saw them all still running:
// the widget extensions (started by chronod), PosterBoard, liveactivitiesd, Spotlight, the Home
// Screen's renderer service and News. They go from a diagnostics root's list.
var justSafariShellOnly = []string{
	"chronod", "PosterBoard", "liveactivitiesd", "Spotlight", "SBRendererServi", "newsd", "NewsScoringServ",
	"GeneralMapsWidg", "HealthBalanceWi", "HealthCycleTrac", "HealthMedicatio", "HealthMentalHea",
	"HomeEnergyWidge", "PrintCenterWidg", "ScreenTimeWidge", "TranslationWidg", "TypeToSiriWidge",
	"WorldClockWidge",
}

// justSafariKeepFor: the keep list for this root: without the Home Screen's names, and with
// CheckerBoard's daemon, when the root boots in the diagnostics environment.
func justSafariKeepFor(root string) []string {
	keep := justSafariKeep()
	if !justSafariDiagnostics(root) {
		return keep
	}
	out := []string{"checkerboardd"}
	for _, k := range keep {
		if !slices.Contains(justSafariShellOnly, k) {
			out = append(out, k)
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
	keep := justSafariKeepFor(root)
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
