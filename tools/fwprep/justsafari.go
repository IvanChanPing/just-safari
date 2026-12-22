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
	"bytes"
	"encoding/binary"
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

// justSafariUnneeded: keep-list names a diagnostics root does without. Safari came up without them in every
// lean CI boot of runs 50963743647 and 50966372516, and every daemon that starts fills pieces of the shared cache.
var justSafariUnneeded = []string{
	"linkd", "contentlinkingd", "biomed", "searchd", "STExtractionSer", "airplayd", "AssetCacheLocat", "automationmode-",
	"PerfPowerTeleme", "PersonalHotspot", "budd", "destinationd", "donotdisturbd", "PhotosFileProvi",
}

// justSafariDrop: more names to leave out of a diagnostics root for one test boot, comma-separated in
// JUSTSAFARI_DROP (set for the install and the boot). Every daemon that starts fills
// pieces of the shared cache, the largest part of the root, but dropping 19 that looked unrelated to
// browsing at once left Safari without a web view and CheckerBoard on its Diagnostics screen
// (run 50927932299), so each group is tried before it goes.
func justSafariDrop() []string {
	return strings.FieldsFunc(os.Getenv("JUSTSAFARI_DROP"), func(r rune) bool { return r == ',' })
}

// justSafariKeepFor: the keep list for this root: without the Home Screen's names
// and those a test drops, and with
// CheckerBoard's daemon, when the root boots in the diagnostics environment.
func justSafariKeepFor(root string) []string {
	keep := justSafariKeep()
	if !justSafariDiagnostics(root) {
		return keep
	}
	drop := justSafariDrop()
	out := []string{"checkerboardd"}
	for _, k := range keep {
		if !slices.Contains(justSafariShellOnly, k) && !slices.Contains(justSafariUnneeded, k) && !slices.Contains(drop, k) {
			out = append(out, k)
		}
	}
	return out
}

// CheckerBoard's one app is hard-wired: CBAppManager -primaryAppBundleID (0x100019870) returns the
// constant CFString "com.apple.Diagnostics" (struct at 0xae270), its open-request whitelist is
// {primaryAppBundleID} (-init 0x1000196e8), and at launch -application:didFinishLaunching
// (0x100014030) launches it only when NSUserDefaults bool remoteSetupCompleted is YES
// (CBUtilities +wasRemoteSetupPerformed 0x10001d4e0): launchPrimaryApp -> CBEndgameViewController
// -viewDidLoad -> -showPrimaryApp -> launchAppWithBundleID. REA on the 24B156 binary, evidence in
// rea/checkerboard/evidence 0209-0232. So, for Safari: the CFString's string pointer (an
// ARM64E_USERLAND24 rebase, target = image offset) is moved to "com.apple.mobilesafari" written in
// the zero header padding after the load commands, its length set to 22, and remoteSetupCompleted
// set in CheckerBoard's preferences (com.apple.CheckerBoard, user mobile). ikernel hashes only the
// CodeDirectory (kernel/codesign.cpp), not pages, so the edited page still loads.
//
// The screen also stays on, as SBDontLockEver keeps it under SpringBoard (data.go): CheckerBoard's
// CBIdleSleepManager asks for an attention timeout of 30.0 s (-init 0x100024464,
// -resetIdleTimerAndUndim: 0x100025bf8) and then calls -dimDisplay (0x100025164), which turns the
// backlight off, locks the HID UI and blanks the screen; the CI's taps later than about 26 s after
// Safari appeared did nothing (lazy-boot runs 50892518809..50900640113). -dimDisplay returns at once.
const (
	cbBinary      = "Applications/CheckerBoard.app/CheckerBoard"
	cbCFString    = 0xae270 // __DATA_CONST.__cfstring entry of "com.apple.Diagnostics"
	cbOldString   = 0x9c193 // its characters in __TEXT.__cstring
	cbNewString   = 0x2d50  // in the zero padding 0x2d48..0x2e98 before __TEXT.__text
	cbPrefs       = "private/var/mobile/Library/Preferences/com.apple.CheckerBoard.plist"
	cbSafariIdent = "com.apple.mobilesafari"
	cbDimDisplay  = 0x25164    // -[CBIdleSleepManager dimDisplay]
	cbPacibsp     = 0xd503237f // its first instruction
	cbRet         = 0xd65f03c0
	// The block CBAppDelegate runs when the primary app's process is gone (0x100014530). Apple's: pop to the first screen
	// (Diagnostics), start an app again only if didMoveToEndgame. Ours: pop without animation (a push during a pop's
	// animation is a UIKit crash), then -[CBAppDelegate launchPrimaryApp], which is how Safari was started at boot.
	cbExitPop    = 0x14580 // mov w2, #1 (animated) before popToRootViewControllerAnimated:
	cbExitLaunch = 0x1459c // bl localServiceClient (x0 = the app delegate); the next instruction is cbExitLaunch+4
)

// mov w2; bl objc_stub::localServiceClient / launchPrimaryApp (0x100074940); bl retain / b to the block's epilogue (0x1000145d0)
var (
	cbExitApple = [3]uint32{0x52800022, 0x94018169, 0x940166c7}
	cbExitOurs  = [3]uint32{0x52800002, 0x940180e9, 0x1400000c}
)

// justSafariCheckerBoardOpensSafari: every byte it relies on is checked first, so another
// firmware's CheckerBoard fails here instead of being half patched. Running it twice is fine.
func justSafariCheckerBoardOpensSafari(root string) error {
	path := filepath.Join(root, cbBinary)
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	le := binary.LittleEndian
	newPtr := uint64(2)<<51 | cbNewString // rebase: next=2 as before, bind=0 auth=0 high8=0
	type write struct {
		off int64
		b   []byte
	}
	var writes []write
	switch {
	case len(b) < cbCFString+32 || string(b[cbOldString:cbOldString+22]) != "com.apple.Diagnostics\x00":
		return fmt.Errorf("%s: not the 24B156 CheckerBoard", cbBinary)
	case le.Uint64(b[cbCFString+16:]) == newPtr && string(b[cbNewString:cbNewString+len(cbSafariIdent)]) == cbSafariIdent:
		// already done
	case le.Uint64(b[cbCFString+16:]) != uint64(2)<<51|cbOldString || le.Uint64(b[cbCFString+24:]) != 21 ||
		le.Uint32(b[20:]) != 0x2d28 || !bytes.Equal(b[0x2d48:0x2e98], make([]byte, 0x2e98-0x2d48)):
		return fmt.Errorf("%s: unexpected bytes, not patching", cbBinary)
	default:
		writes = append(writes, write{cbNewString, []byte(cbSafariIdent + "\x00")},
			write{cbCFString + 16, le.AppendUint64(nil, newPtr)},
			write{cbCFString + 24, le.AppendUint64(nil, uint64(len(cbSafariIdent)))})
	}
	switch le.Uint32(b[cbDimDisplay:]) {
	case cbRet: // already done
	case cbPacibsp:
		writes = append(writes, write{cbDimDisplay, le.AppendUint32(nil, cbRet)})
	default:
		return fmt.Errorf("%s: unexpected bytes at dimDisplay, not patching", cbBinary)
	}
	exit := [3]uint32{le.Uint32(b[cbExitPop:]), le.Uint32(b[cbExitLaunch:]), le.Uint32(b[cbExitLaunch+4:])}
	switch exit {
	case cbExitOurs: // already done
	case cbExitApple:
		writes = append(writes, write{cbExitPop, le.AppendUint32(nil, cbExitOurs[0])},
			write{cbExitLaunch, le.AppendUint32(le.AppendUint32(nil, cbExitOurs[1]), cbExitOurs[2])})
	default:
		return fmt.Errorf("%s: unexpected bytes in the primary app's exit block, not patching", cbBinary)
	}
	if len(writes) > 0 {
		// Written in place: a rewritten file (writeFileAtomic, mode 0644) lost the execute bit and
		// launchd never started CheckerBoard (lazy-boot run 50831595557). Mode, owner, inode and
		// xattrs stay Apple's.
		f, err := os.OpenFile(path, os.O_WRONLY, 0)
		if err != nil {
			return err
		}
		for _, w := range writes {
			if _, err := f.WriteAt(w.b, w.off); err != nil {
				f.Close()
				return err
			}
		}
		if err := f.Close(); err != nil {
			return err
		}
	}
	if err := os.MkdirAll(filepath.Dir(filepath.Join(root, cbPrefs)), 0o755); err != nil {
		return err
	}
	// BKNoWatchdogs: FrontBoard, in CheckerBoard, gives an app 10 s to make its scene and 20 s to launch
	// ("scene-create watchdog transgression"). While pieces of the cache are fetched Safari can need longer; CheckerBoard
	// then dropped its scene and could not end it ("Client not entitled"): Safari ran without a window (lazy-boot run
	// 50959768338, lean8). -[FBProcess _shouldWatchdogWithDeclineReason:] (0x1c594c974) reads this key of the current
	// application's preferences and sets no watchdog when it is true.
	return writePlist(filepath.Join(root, cbPrefs), map[string]any{"remoteSetupCompleted": true, "BKNoWatchdogs": true})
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
