# Just Safari — task journal

## CURRENT STATE / NEXT STEP
- 2026-12-22 RUN 51004204251 (1c7bad9; app code = 1dce02e) = RELEASE CANDIDATE PASSES: phone installs 5 of 5 + control, no guest fault, Safari back in 2-3 s,
  2491-2509 MiB = 2.61-2.63 GB after a session; app on the emulator 22 of 22 (setup 526 s, 3611 MiB fetched). Its "second start" check only saw the filler
  (pgrep's own output satisfied it; test corrected after the run); the second start itself is seen in that run's ikernel.log (new, stand-in started).
  NEXT: the owner was asked whether to publish 0.11.0.38 (merge lazy-cache into main, build.yml releases). Do NOT push main without the yes.
  After the yes: main is an ancestor of lazy-cache -> fast-forward push, watch build.yml, check the release's versionCode (> 1297), signer DC:9C:84:50, copy the
  APK to the repo top level (rule), then read the phone's uploads: imelog.log paths just-safari-setup / -boot / -filler / -gpu.
- 2026-12-22 RUN 51000435003 (1dce02e, the release candidate): 5 of 5 phone installs + control without a guest fault, 2491-2501 MiB after a session. Job `app`
  did NOT get past the device page: the emulator's own system_server was not responding (load 20.8, 55 % of the CPU, our app 10 %) and its dialog lay over the
  app. Test now waits for the load to drop, hides system error dialogs and checks the log for an ANR of our app. App code unchanged since 1dce02e.
- 2026-12-22 RUN 50996626008 (f731d53): ALL GREEN. App on the emulator 20 of 20 checks: setup tapped through, real download + install in 567 s (3607 MiB
  fetched), filler answers through the socket under Android's SELinux, is restarted after a kill, logs reached the server, no crash; app-sheet.png viewed.
  Even the GPU page said YES there (gpu-host ran translated). The second-start check matched the first start's log (fixed), but the log was a new boot's.
  Phone installs 5 of 5 without a guest fault, 2488-2503 MiB = 2.61-2.62 GB after a session (their screenshots not viewed for this run).
  FIXED after it: "for the first time" at every start (no SpringBoard writes IconState), 3.6 GB in the setup text, ninja in build.yml.
  The branch APK must NOT be handed out: versionCode 1306 is above main's next (1260+38), and it offers old 0.11.0.37 as an update. Hand over = a release by
  build.yml on main (0.11.0.38), which the owner's installed app then offers by itself. Waiting for the owner's go for main.
- 2026-12-22 RUN 50992949419 (8727ca6): 5 of 5 phone installs again without a guest fault, Safari back 2-3 s after the kill, 0 parts fetched after setup;
  2528-395 = 2133 MiB = 2.24 GB installed, 2492-2504 MiB = 2.61-2.63 GB after a session. (Screenshots of this run not viewed.)
  Job `app` FAILED AT THE TEST, not the app: the emulator's translated cpuinfo has no "atomics", so the device page rightly refuses. The test now binds a
  cpuinfo with atomics over /system/etc/cpuinfo.arm64.txt before the app starts. Seen working: APK installs, welcome page, device page, no crash.
- 2026-12-22 RUN 50988319082 (e55708b, holed files) = 5 of 5 phone installs pass every screen (sheet viewed: lazy-boot-50988319082/sheet-50988319082.png).
  0 guest faults, 0 CheckerBoard crashes, Safari back 2 s after the kill in all 5, 0 parts "NOT fetched", 0 EFAULT notes. f2fs less the empty 395 MiB:
  2072 MiB = 2.17 GB installed, 2493-2501 MiB = 2.61-2.62 GB after a session (was 2.86). The same 487 parts in all 5: now in phone/holes.txt (490 with
  icudt78l's 0,1,275), so they come during setup (~61 MB more installed, nothing more after a session).
  NEXT: the app on Android, never run so far: lazy-boot.yml job `app` = x86_64 emulator (Android 15), tools/app-emulator-test.py taps through setup with
  the real download, real filler (fwprep built for x86_64), scripts/stand-in-ikernel.sh in place of ikernel. Read app-emulator/checks.txt + screenshots.
  It cannot show: iOS under the app, the GPU host, arm64 fwprep on Android (the -5apk boot covers the APK's ikernel, not its fwprep).
- 2026-12-22 HOLED FILES WRITTEN, NOT BOOTED YET: AppleColorEmoji-160px.ttc, CoreGlyphs and CoreGlyphsPrivate Assets.car, icudt78l.dat (phone/holes.txt) are
  sparse files; user.idroid.have has a bit for each 128 KiB that is there. ikernel fetches a part before read/pread/readv/preadv/aio, keeps missing
  parts PROT_NONE where the file is mapped read-only (SIGSEGV -> lazycache::on_hole_fault), fetches all of it for writable maps and copies, forgets on
  unmap/exec, opens before mprotect/remap. Known limit: a guest system call given a pointer into a missing part gets EFAULT ("EFAULT notes" counts them).
  VERIFIED on the box with a real install: root 1906 MiB (ext4 du, was 2190), filler's `part` answers equal Apple's file, past the end refused.
  Basis: run 50547577873, a browsing session used 0.3 of 139 MB, 45 of 110, 11 of 19, 9 of 36.
  NEXT: read the run; put the parts it fetched into phone/holes.txt so that they come during setup.
- 2026-12-22 RUN 50983921539 (da33547): 5 of 5 phone installs pass every screen the test visits (screenshots viewed), one of them (-5apk) with the static Android
  ikernel out of this branch's APK. 0 guest faults, 0 failed suspends, no sweep. 2363 MiB = 2.48 GB installed, 2712-2729 MiB = 2.84-2.86 GB after a session.
  CheckerBoard's known crash after I kill Safari came once (-5apk): Safari back after 54 s (114 s before log_crash_messages skipped empty pieces), nothing
  extra fetched. It is still open: 2 of the last 9 phone boots.
  APK built by CI: 32.8 MB, package com.ivanchanping.justsafari, versionCode 1303, signed with the fixed key (DC:9C:84:50...). An artifact, not released.
  NOT TESTED ANYWHERE: the app itself on Android (Filler.java, setup screens, the Android fwprep) and GPU drawing.
  NEXT: AppleColorEmoji-160px.ttc (133 MB) and SFSymbols CoreGlyphs Assets.car (105 MB) in pieces, so there is room to spare under 3 GB.
- 2026-12-22 RUN 50980458556 (76eb70e) = BEST PHONE INSTALL: 4 of 4: Safari up in 38-49 s, apple.com, menu, share sheet, keyboard, test page, file menu, password,
  print all seen in the screenshots. 0 guest faults, 0 failed suspends. f2fs: 2363 MiB = 2.48 GB installed, 2722-2728 MiB = 2.86 GB after a session (3 boots).
  Boot 1: after I killed Safari, CheckerBoard died too (setDeferringRuleBehavior while the scene is active, known) and Safari was back only after 114 s,
  3.27 GB used. THE SWEEP IS OURS: log_crash_messages (kernel/signals.cpp) reads every image of the cache for a crash message, so each guest crash
  fetched 390 MB. FIX: lazycache::filled(), images in empty pieces are passed over. CheckerBoard's crash itself is still there (1 of 4).
  .ikernel-shm = IOSurface files (screen buffers, 7-18 MB each) and mem-N, 194-244 MiB while iOS runs.
  NEXT RUN also builds this branch's APK (artifact, no release) and boots its Android ikernel (-5apk). Setup now asks for 2.9 GB free.
  AFTER THAT: emoji font (133 MB) and SFSymbols (105 MB) in pieces; main branch release only when it fits with room to spare.
- 2026-12-22 RUN 50975811463 (09526db) = MY REGRESSION, cause found: 4 of 4 installs had Safari up in 39-50 s but froze or crashed later (no share sheet, 11
  allocator crashes in 3 of 4); the ipsw control was fine. CAUSE: taking 1514 unread files off keep.txt also took 1174 folders with it, one of them
  IOKit.framework: IMWeakLinkSymbol("kIOMasterPortDefault") returned NULL and apsd, webprivacyd, identityservicesd died at start, absd never ran.
  A guest crash is followed by a sweep of ~1024 reads over the whole cache (seen after crashes in earlier runs too; who does it is not
  known), here 390 MB of fetching while Safari started; then threads did not stop within ikernel's 1 s and Safari's allocator aborted.
  FIX (not yet booted): phone/unread.txt keeps the folders, its files are placeholders; thread_suspend waits 10 s, as XNU waits without limit.
  RULE: a file iOS never reads can still matter by its folder being there.
  MERGED PIECES: 17.5k files instead of 47.7k, mappings 48k -> 18.5k. Install 2339 MiB (was 2507).
  THE UNEXPLAINED GROWTH = .ikernel-shm, 244 MiB of ikernel's shared memory files beside the root (du.txt); the next run lists them.
- 2026-12-22 RUN 50972647490 (cac9ba7) = THE PHONE INSTALL BOOTS: 4 of 4 `install -phone` roots on f2fs (one with a slow filler): Safari's screen after 64-76 s,
  0 guest crashes, 0 host faults, reopened 2-3 s after a kill. Viewed (install 1, 2, 4slow): Start Page, apple.com, share sheet, keyboard, and in 1 and 4slow
  the test page, file menu, password, print. Boot 2's later pages do not count: my tap typed ".com" into 127.0.0.1. Install 3 and ipsw not viewed.
  Install time 1.5 to 5.5 min on the runners, 3.75 GB fetched.
  SIZE (df on f2fs, less 395 MB of the empty 24 GB file system): 2507 MiB = 2.63 GB after the install, 2970 MiB = 3.11 GB after one boot: TOO BIG for 3 GB free.
  Growth 463 MiB (install 1): iOS wrote 146, 103 fetched on opening (Music, Freeform, Health, Measure, SequoiaTranslator: the share sheet), ~215 UNEXPLAINED.
  CHANGES for the next run: (1) neighbouring cache pieces merged up to 512 KiB (FILE.pieces/orders, kernel/lazycache.cpp head/span): 47.7k files ->
  about 17.5k, -118 MiB, and mappings per process 48k -> about 18k; (2) other apps' files are "x" (stay empty unless run); (3) 1514 listed files that
  none of the 5 boots read (34 MiB) are placeholders now; (4) out/du.txt shows where the rest is.
  If still too big: AppleColorEmoji (133 MB) and SFSymbols CoreGlyphs (105 MB) are whole files of which only parts are read: could be pieces too.
- 2026-12-22 APP SIDE WRITTEN (09ceded; compiles with javac, never run on Android): Filler.java starts `libfwprep.so cachefill` before each boot and when the
  app finds an iOS already running, starts it again if it ends, uploads ikernel.log / filler.log / gpu-host.log 90 s, 5 min and 15 min after a start
  (imelog just-safari-boot, -filler, -gpu) and writes var/idroid/home-ready once a MobileSafari process exists: the app's splash and touch block wait for
  that file, which only SpringBoard's start used to cause. FirmwareInstall passes -phone -shell checkerboard -languages. hasFirmware asks for
  System/Library/xpc/launchd.plist, so the old v0.11.0.33-37 root counts as none. build-just-safari.sh builds and packs our ikernel.
  CI run 50972087191: the 4 install jobs stopped at `apt install linux-modules-extra-...` (Ubuntu dropped that package, LP #2042831); no result. Cancelled.
  STILL TO DO for the app: storage check and texts (after the f2fs size is known), an APK built on this branch as an artifact, CI booting the
  APK's own static libikernel.so. GPU drawing under CheckerBoard has never been run anywhere.
- 2026-12-22 SLICE 4 STARTED: the phone install exists: `fwprep install -remote-ipsw URL -phone -shell checkerboard` (tools/fwprep/phoneinstall.go, filler.go).
  VERIFIED on the box (x86, stand-in for ikernel, real Apple server): 73 s, 3.76 GB fetched (611 MiB of it twice), root 2228 MiB, 6.2k folders, 18.4k
  placeholders; launchd jobs kept = CI's full boot less the 14 dropped names; every file the lean boots read is there. Go tests pass, kernel files
  syntax-checked. NOT booted yet.
  How: listed files whole; other files in the same folders are placeholders marked user.idroid.lazy "[x ]VOL INODE"; ikernel lazycache::file()
  fetches one when iOS opens it (x: only when it is run; those are phone/minus-*.txt, which iOS opens at every boot without needing them), so a file
  the list misses is no longer read as zeros. The GPU path was never run on CI (it draws on the CPU): this is what covers its files; folders with
  .metallib are kept. 11273 of the 11310 cache pieces lean boots use are the same in all 8: phone/pieces.txt, fetched during setup.
  The filler's socket path on a phone is longer than a socket address holds (107): both sides go through /proc/self/fd. The filler opens the
  IPSW at the first request (iOS starts offline), and a second filler waits for the first to end.
  Lists moved: docs/phone-*.txt -> tools/fwprep/phone/. tools/fwprep/tree.go dumps Apple's whole file tree by range in under 2 minutes.
  SIZE RISK: on a phone's f2fs every file and folder costs 4 KiB that ext4's du did not show: 48k pieces = 187 MB. CI now installs on f2fs (df).
  NEXT: read the run of this commit (lazy=install 1-3, 4slow; ipsw as the control). Then the app: Kernel.java starts the filler, hasFirmware asks for
  System/Library/Caches/idroid/phone-install (the old v0.11.0.33 root on the owner's phone has sbin/launchd but not that), FirmwareInstall passes -phone
  -shell checkerboard -languages, storage check, our ikernel in the APK (build-just-safari.sh takes the official one today).
- 2026-12-22 RUN 50966372516 (988aa28): 10 of 10 boots (8 lean, 2 with a slow network): Safari up, 0 crashes of any program, reopened in 2 s. Viewed
  (ipsw, on, lean1, lean2, lean8slow): share sheet (not in lean1's shot), number keys, http://127.0.0.1 test page, file input menu
  (Photo Library / Take Photo / Choose File), password field + keyboard, print options with preview. Lean 2496-2501 MiB = 2.62 GB in 8 of 8.
  With 50963743647 that is 20 boots in a row without a crash of Safari or CheckerBoard. NOT tested: picking a photo, filling a saved password, camera.
  Cosmetic: noise or black in the status bar on some pages, clock missing (full boots too). NEXT: SLICE 4, the phone install.
- 2026-12-22 RUN 50963743647 (f074592) = BEST SO FAR: Safari's screen in 10 of 10 boots (8 lean, 2 of them with every 60th piece 2.5 s late), 0
  allocator crashes, 0 suspends given up, 0 host faults, 0 CheckerBoard crashes, reopened within 2 s after kill in 10 of 10.
  1) BKNoWatchdogs WORKS: 5 lean boots went over scene-create (10 to 19 s); log: 'Not terminating "app<com.apple.mobilesafari...' for violated
     provision because: "override default is set"', and all 5 drew Safari.
  2) SHARE SHEET OPENS (AirDrop, Copy, Bookmark, Reading List, More) in ipsw/on and the lean boots viewed. In lean1/4/5/8 later
     screenshots show an empty full-height sheet: the sheet came after my next tap, which hit an item in it (hypothesis: AirDrop, whose
     Assets.car was not on the list). 8 files, 4 MiB added; the test now waits for the sheet's process.
  3) One StickerPickerService crash (brk 0x2b450abac) in lean7slow; not looked into.
  Lean 2468-2493 MiB = 2.6 GB, 2637 once. NEXT RUN: tools/testpage at http://127.0.0.1 (typed on the number keys): file input, password
  field, print. After that: phone install (slice 4).
- 2026-12-22 RUN 50959768338 (6a54085, os_log in ikernel.log) = THREE CAUSES FOUND, fixes written, unit tests pass, NOT yet booted:
  1) BLANK SAFARI: CheckerBoard's FrontBoard gives Safari 10 s for its first scene ("scene-create watchdog transgression ... 10.00
     seconds"); then it drops the scene, and "Termination failed ... Client not entitled": Safari lives on without a window. 0 such lines in the 9
     good boots, 2 in lean8 (screen after 401 s, when CheckerBoard had crashed and restarted; that crash followed process-launch, 20 s).
     Fix: BKNoWatchdogs = true in com.apple.CheckerBoard's preferences, Apple's own switch (-[FBProcess _shouldWatchdogWithDeclineReason:]
     0x1c594c974, read from the 24B156 cache). My reopen patch was not the cause.
  2) SHARE: RunningBoard "Launch failed" for osservice<com.apple.sharinguiservice>: our launchd trim removed its on-demand job. Back:
     SharingUIService, AutoFillSuggestions, PhotosViewService, AuthorizationPromptService, LocalAuthenticationUIService, PassbookUISceneService,
     MediaRemoteUI. (CheckerBoard's whitelist was NOT the reason seen.) sharingd no longer aborts on the lean list (0 of 8).
  3) ALLOCATOR CRASH left over (1 in lean8): the thread was "running", call_state 0. Hypothesis: a run of write faults, always caught in the
     SIGSEGV handler. fault_stand/fault_go now cover SIGSEGV service as well as piece fills.
  Lean 2480-2486 MiB in 6 of 8, 2640 where CheckerBoard restarted. OPEN: CheckerBoard's setDeferringRuleBehavior crash after a killed
  Safari (lean3: reopened after 92 s). NEXT: read the run of this commit (lean7slow/lean8slow = bad network).
- 2026-12-22 RUNS 50955126274 (6566a6a, WITH the suspend fix) and 50955094920 (test/slow-red-3, WITHOUT), 10 boots each:
  1) ALLOCATOR CRASH: without 11 in the two -slow boots + 2 in lean boots; with 0 in -slow, but ONE left in lean6 (one suspend given up):
     another path. ikernel now logs where such a thread is (call_state, /proc/self/task/T/syscall).
  2) BLANK HANG: with the fix 1 of 6 lean boots, without 2 of 6: NOT the fix. SIGPWR stacks (lean1): Safari's main thread and every other one idle
     in mach_msg/workq, no web process started; CheckerBoard's main thread idle too. So Safari runs but got no window (hypothesis). "Safari
     61 s after CheckerBoard" looked like a timeout but good boots have 61 s too and blank ones 52-55: dropped. SUSPECT: blank lean boots are
     only in runs after f7bf91c (reopen patch); not shown.
  3) SHARE with sharingd: full boots still show no sheet although Safari reads ShareSheet.framework (CheckerBoard's open-application
     whitelist is {primary app}, 0x10001afd8: SharingUIService may be refused, hypothesis). Lean boots: sharingd aborted 24 times in
     +[_PSConfig _loadPlistNamed:abortOnFailure:] (PeopleSuggester.Config.Default.plist not on the list) and Safari froze: 71 files, 5.3 MiB added.
  NEXT RUN: 8 lean + ipsw + on, with CheckerBoard/MobileSafari/sharingd/SharingUIService's os_log in ikernel.log
  (IDROID_ARGS --log stderr --only ... --guest-env OS_ACTIVITY_DT_MODE=1; new log kind kStderr). Read a blank boot against a good one.
- 2026-12-22 RUNS 50951398246 (a197a94, WITH the suspend fix) and 50951366754 (test/slow-red-2, WITHOUT):
  1) ALLOCATOR CRASH: without 3 crashes / 3 suspends given up, in both -slow boots; with the fix 0 / 0 in all 7 boots. Two host faults
     (pc 0x8000010, 0x42a62c) only without it.
  2) SAFARI REOPENS after kill -KILL: a new MobileSafari in 14 of 14 boots, usually within 3 s, with its tabs. In 2 of 14 CheckerBoard itself
     crashed first (0x18510aff0 -[_UISceneEventDeferringHostComponent setDeferringRuleBehavior:], "changing deferringRuleBehavior while the
     scene is active is not permitted": launchPrimaryApp ran while the old scene was still active); launchd restarted it, 63 s once. OPEN.
  3) BLANK HANG, OPEN, blocks a phone build: Safari alive, clock running, its window never drawn, for minutes: with the fix lean1 + lean3
     (slow2 until ~2:24), without it slow1 (and slow1 of 50947823437). Was there before the fix (maybe also the -slim hang of 50933041279);
     whether the fix makes it more frequent is NOT known (2 of 6 lean with, 0 of 6 without).
  Lean list otherwise good: 2445 MiB. NEXT: both arms again, 6 lean boots each, SIGPWR stacks when Safari is blank (out/stacks.txt, ikernel.log).
- 2026-12-22 SHARE (written, not booted): our keep list had no sharingd, which serves com.apple.sharing.sharesheet (iDroid #471, PRs 579 + 654:
  on demand; fixed Share on a Galaxy S24 Ultra). Back on the keep list + usr/libexec/sharingd on the phone list. Unknown: whether
  CheckerBoard shows the sheet (SharingUIService is a process of its own). Push after runs 50951398246 (lazy-cache a197a94) and
  50951366754 (test/slow-red-2, same without the suspend fix) are read.
- 2026-12-22 RUNS 50947835783 (5535abe) and 50947823437 (a2f50d3 = same without the kernel fix): all jobs "failure" = MY TEST, `docker exec
  idroid kill` (no such program in the image) ended the step before the logs were saved: no ikernel.log from either run. Screenshots viewed:
  - KEYBOARD FIXED on the lean list: page menu, address bar, a letter (suggestions), Go (apple.com loads), tab view all work in lean1-3,
    ipsw and on of 50947835783; lean 2445 MiB = 2.56 GB in 3 of 3.
  - SHARE OPENS NOTHING, in full boots as well (menu closes, no sheet, no new process): not the list; CheckerBoard may not host the sheet
    (hypothesis). OPEN.
  - -slow boots: still a blank Safari when the taps began, with and without the fix: the before/after test says NOTHING yet.
  Test changed: sh's kill, logs saved by an EXIT trap, waits (600 s) for Safari's first screen, else dumps guest stacks. Rerun both.
- 2026-12-22 RUN 50944784242 (a3a1cec) = THE LEAN LIST WAS BROKEN FOR THE KEYBOARD, and an old crash is explained:
  1) lean1 + lean3: tapping the address bar killed Safari: "The UIKit artwork manager should never be nil ... UIKit_Artwork.bundle
     missing" (UIKitCore.framework/Artwork.bundle/Assets.car was emptied; TextInputUI KBLayouts_*.dat too). ipsw/on: menu and keyboard fine.
     The list had been measured in boots that never opened the keyboard. 53 files / 15 MiB added (a2f50d3). RULE: a feature counts
     only after a full boot has used it and its files are on the list. Not yet used: AutoFill, photo/file picker, print.
  2) lean2: brk 0x19b23815c = _pas_crash_with_info_impl0 <- _scavenger_thread_main (allocator of the WebKit inside the real Safari
     engine, Apple's iOS build): its thread_suspend failed. 5 such crashes in 4 runs (50817604109, 50854086408, 50900640113 x2, this),
     each with one "ikernel: thread_suspend: thread N did not stop in a second": 5 of 5. Also in full boots. Hypothesis: the thread was
     waiting in the SIGBUS handler for a cache piece (35 fills > 1 s in lean2, up to 7.8 s), where ikernel could not stop it.
     Fix (kernel/signals.cpp SIGBUS): during the fill the thread stands with its fault registers as in a call (call_state/in_call), parks after.
  TEST: every 100th piece 2.5 s late (-slow1/2). BEFORE = branch test/slow-red (a2f50d3, no kernel fix), AFTER = lazy-cache.
- 2026-12-22 SAFARI CRASH -> REOPEN SAFARI (written, unit tests pass, NOT yet booted). Cause read in REA (evidence 0252-0281): CBAppManager
  processManager:didRemoveProcess: posts AppManagerPrimaryAppDidExit; CBAppDelegate's block 0x100014530 pops to its first screen
  (Diagnostics) and starts an app again only if didMoveToEndgame. Patch (cbExitOurs, justsafari.go): pop without animation, then
  -[CBAppDelegate launchPrimaryApp] (stub 0x100074940), then the epilogue. lazy-boot now kills MobileSafari at the end and shoots
  relaunch.png. Unknown until booted: a Safari that dies at every start would be reopened in a loop (no back-off).
  NEXT: read run 50944784242 (a3a1cec: ui-menu/ui-address in ipsw, on, lean1-3), then push this commit = next run.
- 2026-12-22 RUN 50942188945 (35ed972): all 7 boots PASSED (14 screenshots viewed, no fault lines; bluetoothd watchdog abort only in
  ipsw/on). -lean (programs + context off the list) 2404 and 2402 MiB = 2.52 GB; -programs alone 2503, -context alone 2649, plain phone
  3298 (9/9). -slim-based boots: 7 passes, 1 hang (50933041279, unexplained). Breakdown lean: cache 1347, kept files + iOS writes 889,
  folders 133, other 31. NEXT RUN: -lean1..3 against ipsw/on with Safari's page menu and address bar + keyboard tapped (ui-*.png).
  STILL TO TEST: share sheet, AutoFill, photo/file picker, print. STILL TO FIX before a phone build: Safari crash must relaunch Safari.
- 2026-12-22 RUN 50940004996 (22408f0): -slim (128 KiB pieces + 14 daemons fewer) PASSED 3 of 3, 2749/2751/2751 MiB, no fault or
  abort line in ikernel.log, apple-later.png + closex.png of all 6 boots viewed; largest process 49080 mappings of 65530. The one
  -slim hang (50933041279) did not come back and stays unexplained (-slim so far 3 passes, 1 hang). lazy=phone PASSED (8/8), 3293 MiB.
  CORRECTION to the two entries below: ContextKit is NOT left over from a dropped daemon. ContextService runs once a page is open and
  reads its index (96 MiB) in all 3 -slim boots. Rebuilding the list from -slim boots saves at most 32 MiB.
  FOUND: main programs of apps/extensions that never ran in any of the 6 boots (read once while registering) = 209 MiB, after
  sparing everything Safari may call (sharing, passwords, pickers, print, camera, keyboard, speech, translation; by name).
  NEXT RUN: docs/phone-minus-programs.txt (715 files), docs/phone-minus-context.txt (20 files): -programs, -context apart, both
  as -lean1/-lean2. Hoped for ~2450 MiB (hypothesis). Not covered by any test: share sheet, AutoFill, pickers, printing.
- 2026-12-22 RUN 50937409375 (5ff848c): lazy=phone PASSED (7/7), 3293 MiB. -128k PASSED under limit 65530 (largest 49049
  mappings), 2950 MiB (pieces 1426); -128k-free 2937. -drop14 PASSED, 3094 MiB (pieces 1698). So the -slim hang of 50933041279
  is neither change alone; expected -slim size ~2750 MiB. NEXT RUN: -slim1..3, with guest stacks dumped (out/hung.txt +
  ikernel.log) when Safari does not appear in 300 s. After that: rebuild the phone list from -slim boots (ContextKit ~100 MiB
  is on the list for a daemon that no longer runs).
- 2026-12-22 RUN 50933041279 (7e302a3): lazy=phone PASSED under Android's vm.max_map_count 65530 (6/6 with the new list; largest
  process MobileSafari 25282 mappings), 3297 MiB. -slim (128 KiB pieces + 14 daemons fewer) FAILED: CheckerBoard up at 31 s but
  no frame ever, no MobileSafari, no error line in ikernel.log; processes sit at ~48200 mappings. Two changes at once, cause
  not known. NEXT RUN: -drop14, -128k, -128k-free (limit lifted) apart.
  If 128 KiB is worth it but the limit bites: map a lazy range once from an empty file and MAP_FIXED each filled piece from ONE
  sparse file per cache file (neighbours merge, no 24049 placeholder files); needs the guest's current protection per piece.
- 2026-12-22 RUN 50931112034 (8f53e77), all 7 apple-later.png viewed: ONLY the accounts group (identityservicesd, nanoregistryd,
  nanoregistrylaunchd, followupd, manageddeviced) breaks Safari (Diagnostics screen). links/airplay/setup groups harmless.
  lazy=phone PASSED (5/5 with the new list), 3298 MiB. Cache pieces: base 2014, links 1944, airplay 2011, setup 2013 MiB, so
  daemons are a small lever. bluetoothd's watchdog abort goes with ~237 MiB more pieces (2014 vs 1776 in boots without it).
  Bigger lever: piece size (1 MiB -> 256 KiB was 3240 -> 2230 MiB). Limit: one mapping per piece and Android's
  vm.max_map_count 65530: 128 KiB = ~48000 mappings, 64 KiB = ~95000 does not fit without remapping filled pieces from one
  sparse file. lazy-boot now sets 65530 in every boot (all earlier passes ran with the runner's own limit!) and prints the
  largest mapping counts. NEXT: does -slim (128 KiB, 14 daemons fewer) pass, and what does it weigh?
- 2026-12-22 RUN 50927932299 (00e25b5) BROKEN in all 3 boots (CI "success" is not a pass): with 19 daemons dropped MobileSafari
  runs but no WebKit process of Apple's iOS build appears, and CheckerBoard falls back to its "Diagnostics & Repair" screen
  (ipsw apple-later.png viewed; on boot has the same image). The phone boot is white: CheckerBoard aborts there, "UIKit artwork
  manager should never be nil" (UIKit_Artwork.bundle not on the phone list) = also the explanation of the CheckerBoard brk
  0x187eefa30 after Safari's crashes in 50911801116 and 50914761540. Its 3099 MiB does not count.
  Reverted: nothing is dropped by default; JUSTSAFARI_DROP (env, install + boot) drops names for a test; lazy-boot has four
  extra lazy=on boots, one per group of the 19. LAST GOOD: 24ae576, 3286 MiB, 4/4. NEXT: which group breaks Safari, and how
  many MiB of pieces each harmless group saves.
- 2026-12-21 RUN 50925944117 (24ae576): lazy=phone PASSED (4/4 with the new list) without 198410 empty .lproj folders; root
  after the boot 3286 MiB (cache 1774, kept files + iOS's writes 1312, folders 158, other 41). apple-later.png viewed.
  Now cutting daemons no page needs (justSafariNotBrowsing, justsafari.go): each one that starts fills cache pieces. Kept on
  purpose: locationd, cameracaptured, media, accounts (pages use them). bluetoothd, seld, aonsensed, WirelessRadioManager are
  in iDroid's launchdCoreKeepLabels, not touched. NEXT: pass + size? then ContextKit asset ~100 MiB.
- 2026-12-21 RUN 50923114980 (690ca84): lazy=phone PASSED (3/3 with the new list) without 31299 unlisted system folders, but
  4085 MiB after the boot (cache 1774, kept files + iOS's writes 1336, FOLDERS 933, other 41): 206112 folders Apple ships empty
  stayed. In the partial local root (tmp/js-shells/root3) 282 of 283 empty folders are NAME.lproj language markers.
  trim-root.py now removes the empty .lproj of all languages but English/Base. CORRECTION: other apps' bundles (237 MiB) are
  NOT a possible cut: read-files.txt lists their apparent size, they are already emptied. Real cuts left: ContextKit ~100,
  locationd 38, iOS's own writes ~290 (IntelligencePlatform 62, Biome 30), and the cache (1774) through fewer daemons.
  UNKNOWN for the phone: /data on f2fs also spends a 4 KiB block on every file's inode, emptied files and the 24049 cache piece
  placeholders included; measure on the real file system before promising a size.
  NEXT: does lazy=phone pass without the .lproj markers, and what is the size?
- 2026-12-21 RUN 50920152141 (349b346): lazy=phone PASSED again (2/2 with the new list): apple.com + a tap to the Store page,
  no faults in any boot. MEASURED after the boot: 4194 MiB = cache pieces 1777 + kept files 1319 (iOS's own writes included) +
  FOLDERS 1056 (268635 folders x 4 KiB) + other files 41. The xattr-block guess was wrong: emptied files take 0.
  trim-root.py now also removes system folders (not private/) that hold no listed file. Expected ~3.2 GB after that; then cut
  other apps' bundles 237, ContextKit 96, locationd 38. NEXT: does lazy=phone still load apple.com without those folders?
- 2026-12-21 RUN 50918175709 (ad7797d): lazy=phone PASSED, screenshots viewed: apple.com fully loaded, a tap then opened the
  Apple Store page (apple.com/store), Safari alive to the end, 0 host faults / guest faults / false SIGBUS in all 3 boots.
  n=1 with the new list; the 0x40000 crash cause was never named, only gone. Cosmetic: on the store page the status bar area is
  black with the clock missing (closex.png), not checked in a full boot.
  SIZE CORRECTION: "root disk use 2080 MiB" is BEFORE the pieces arrive (cache folder 1.1 MiB then), so earlier totals of
  2.4-3.0 GB were WRONG: 2080 + 1776 pieces + ~277 written ~= 4.0 GB. Kept files are only 1043 MiB of the 2080; hypothesis:
  ~254k emptied files each hold a 4 KiB xattr block (~1 GB). The after-boot du line never printed (grep without a match under
  -e). trim-root.py now prints blocks per kind, also --measure after the boot.
  NEXT: read that breakdown; phone install = do not create the emptied files' blocks; then cut the list (candidates seen:
  other apps' bundles 237 MiB read, emoji 133, SFSymbols 123, ContextKit 96, locationd 38).
- 2026-12-21 RUN 50914761540 (da8d210, repeat, no code change): lazy=phone LOADED apple.com (apple-later.png viewed), then
  MobileSafari host fault pc=lr=0x40000 again, then a 2nd fault pc 0x42a5cc addr 0x1c8 (screen stays, page frozen). That jump:
  2/2 trimmed boots since the idle fix, 0/4 full ones. It is a fault in ikernel's host code, not guest code; cause OPEN.
  FOUND (1): the phone list was built from runs 50877908573 + 50892518809 in which apple.com NEVER opened (idle blank; emoji
  font never read). Rebuilt from 4 full boots (2 loaded the page) + small files the trimmed boots read empty. Adds ~255 MiB
  (AppleColorEmoji 133, ContextKit asset ~100). FOUND (2): lazycache on_fault counted repeats per PROCESS: >3 threads
  waiting for one slow piece at one address = false "piece N, which is full" SIGBUS (killed cloudd, trustd). Now per thread;
  tests/host/lazycacheracetest.cpp fails 3/3 on the old code, passes 3/3 on the new. (3) artifacts now carry ikernel.sym.gz:
  addr2line -fCe ikernel.sym PC for host faults (frames 0x42efb4 / 0x42a5cc belong to the build of da8d210).
  NEXT: read the new run: does 0x40000 come back in lazy=phone? If yes, symbolize its host frames; if no, still not proof (n=1).
- 2026-12-21 RUN 50911801116 (idle fix): PROVEN on CI, screenshots viewed. Panel stays on; taps 34-73 s after Safari changed
  the screen in 3/3 boots; ipsw boot = apple.com fully loaded. lazy=phone (list fc02d1d): full Start Page with favorites (so
  the empty page was the idle blank), then after the Apple tap MobileSafari DIED: host fault signal 11 pc=lr=addr 0x40000,
  then CheckerBoard brk pc 0x187eefa30, screen white. apple.com NOT yet loaded with the trimmed root. 958 emptied files read
  in that boot (tmp/phone4-missing.txt, mostly framework Info.plists); cause of the crash not known. Sample of 1; the full
  ipsw boot had a different MobileSafari crash in 50900640113 (brk 0x19b23815c).
  Owner OK'd force-push: lazy-cache messages rewritten without the Claude co-author line, same files: 53c294a->8ce4682,
  fc02d1d->a0b561e, 84c04ac->e880bf1 (old tip: local branch backup/lazy-cache-before-trailer-strip).
  NEXT: root cause of the pc 0x40000 crash (repeat the phone boot; is it the trim or ikernel?).
- 2026-12-21 TAP PROBLEM = CheckerBoard's 30 s IDLE BLANK (read in REA, rea/checkerboard/evidence *idle-*, *idle2-*):
  CBIdleSleepManager -init / -resetIdleTimerAndUndim: set AWAttentionAwareness timeout 30.0 s -> handler 0x100024634 ->
  -dimDisplay 0x100025164 (backlight 0, HID UI locked, _screenBlanked). iDroid's SBDontLockEver covers SpringBoard only.
  All boots fit: taps 8-26 s after MobileSafari changed the screen (7/7), taps 26-60 s after never did (5/5). My
  `safari-icons` wait pushed taps past it. Would hit the phone too (Safari dark after 30 idle s).
  FIX: justSafariCheckerBoardOpensSafari also turns -dimDisplay's first instruction (0x25164 pacibsp) into ret; test
  TestCheckerBoardOpensSafariAndStaysOn passes on a synthetic and the real binary (30 bytes differ). lazy-boot.yml now logs
  the tap's exit code and panel.py's "frame N ... panel on/off", and says NO MobileSafari when the wait times out.
  HYPOTHESIS (this run tests it): the trimmed boot's empty Start Page was the last frame before the 30 s blank.
  OPEN: run 50900640113 ipsw: MobileSafari pid 113 died, brk pc 0x19b23815c (lr 0x19a5ee4a4), seen once; cloudd SIGBUS on
  full piece .50/252 (ipsw + phone boots). Commits 53c294a + fc02d1d were pushed WITH a Claude co-author line (owner rule:
  none on GitHub); removing it needs a force-push = ask owner.
- 2026-12-21 RUN 50900640113 (fc02d1d): lazy=phone -> MobileSafari RUNS (ps), CheckerBoard 141 s, Safari 224 s. trim kept
  8217 files 793 MiB, root on disk 1828 MiB before boot (cache pieces incl.); after boot pieces 1978 MiB, iOS wrote 248 MiB.
  Screen (apple-later.png viewed): Safari toolbars drawn but page area EMPTY (no Start Page / favorites) and the address
  field is missing from the bottom bar. Emptied files read this run (tmp/phone3-missing.txt, 52): other apps' main
  executables in private/var/containers (Maps, Freeform, Music... read in the ipsw runs too) + a few small AppPlaceholders
  SharedWebCredentials json / FileProvider override Info.plist / MessageSecurity plists. Which one blanks the Start Page is
  NOT known. ALSO: in this run the Apple tap changed nothing in ALL 3 boots (lazy=on shots byte-identical 424697 B), so the
  tap step itself is unreliable now and can't prove page loads. cloudd SIGBUS on full piece .50/252 again (both runs).
  NEXT: (a) fix the tap step (it is the test's eyes); (b) find what the blank Start Page needs (compare phone vs ipsw
  read-files of MobileSafari / com.apple.Safari* paths).
- 2026-12-21 RUN 50896386710 (53c294a, dispatched: docs/ pushes don't trigger lazy-boot.yml -> use --dispatch): lazy=phone
  got past launchd (CheckerBoard up 76 s) but MobileSafari NEVER launched (no MobileSafari in any ps-*.txt; screen blank
  white; the "MobileSafari process at 378 s" timeline line is printed even when its wait loop times out = misleading).
  262 files read there had been emptied: 213 /Applications/*/Info.plist, InputUI, 43 containermanagerd
  System/Dead/deleting.<random>/*/metadata plists (hypothesis: containermanagerd reaped other apps' containers whose
  metadata we emptied). Also cloudd SIGBUS on a full cache piece (.50 piece 252; not Safari, unexplained). trim: kept 6536
  files 650 MiB, root on disk 1680 MiB before boot. FIX fc02d1d: keep every read /Applications file + other apps' read
  bundle files < 64 KiB (6.7 MiB) -> 13167 list lines; trim-root wildcards deleting.XXXXXX. Run via --dispatch, log
  tmp/ci-run-phone3.txt. NEXT: read phone3 result (MobileSafari in ps? apple.com?).
- 2026-12-21 RUN 50892518809 (c6805b9): lazy=phone FAILED early: launchd aborted "No service cache" at boot (ikernel.log
  line 688) because trim-root emptied System/Library/xpc/launchd.plist = fwprep's rewritten job cache (launchd.go:598);
  the keep list had dropped every file with mtime >= boot start, which wrongly included fwprep-rewritten files
  (.launchd.own/.sha256/launchd.plist). trim before that: kept 6523 files 649 MiB, emptied 256665 files 14012 MiB,
  root 15715 -> 1680 MiB on disk (cache pieces included). FIX 53c294a: keep list = every atime-read non-cache file of
  runs 50877908573 + 50892518809, any mtime (10795 files). Re-run via tools/ci-lazy-boot.sh (log tmp/ci-run-phone2.txt).
  Same run, ipsw boot: Apple tap at 163 s still did NOT open apple.com (apple-later.png = Start Page, bottom bar shows an
  "Edit" pill instead of the address field; cause unverified); lazy=on boot's tap did change the screen. NEXT: read the
  phone2 result; then look at why the tap is ignored under ipsw.
- 2026-12-21 STEP 1 (phone install list) c6805b9 pushed: docs/phone-keep-files.txt (6566 files, 683.9 MiB = run 50877908573
  read-files minus other apps' containers and /Applications except CheckerBoard) + tools/trim-root.py (empties every other
  file as a sparse same-size file before boot) + lazy-boot matrix entry {lazy: phone} + `settle safari-icons 30` before the
  Apple tap. tools/ci-lazy-boot.sh running in background (log tmp/ci-run-phone.txt). NEXT: read lazy-boot-phone-checkerboard-ours
  (trim-root.txt, root disk use, apple-later.png): page loads = list is enough; then slice 4 phone install with that list.
- 2026-12-21 RUN 50877908573 (7a41f7d, via tools/ci-lazy-boot.sh, exit 0) lazy=ipsw MEASURED (atime self-check OK):
  non-cache files iOS read = 8470 files 1269.2 MiB; iOS wrote 2864 files 323.7 MiB; cache pieces 1978.4 MiB (1970 served,
  3384 MiB fetched). Read split: other apps' bundles in private/var/containers 444.8 MiB (Maps 75.6, Freeform 42, Music 40.6,
  Journal, Health, Weather...: read by app registration, not by Safari), /Applications except CheckerBoard 140.5 MiB
  (MobilePhone, MomentsUIService, DiagnosticsService plug-ins...), rest (Safari, frameworks, daemons, data) 683.9 MiB.
  Biggest single files: SFSymbols CoreGlyphs Assets.car 104.6 MiB, locationd 38.4, icudt78l.dat 34.4.
  ESTIMATE (not measured as a whole): phone = 684 MiB files + ~1.98 GB cache + ~0.32 GB iOS writes ~= 2.9-3.0 GB if the other
  apps are not installed -> right at the 3 GB limit. This run's apple.com tap did NOT load the page (apple-later.png = Start
  Page with placeholder "A"; tap at 159 s, 8 s after MobileSafari): tap timing flaky under ipsw (run 50858709266 did load).
  NEXT: (1) phone install list = read-files minus other apps/Applications; (2) cut cache further (fewer daemons under
  CheckerBoard, e.g. locationd/bluetoothd/identityservicesd if Safari runs without them); (3) wait for page-ready before tap.
- 2026-12-21 SLICE 4 started (owner "keep goin"). Mapped (read): app FirmwareInstall.java runs libfwprep.so install
  -remote-ipsw (no -shell yet); install.go remote path keeps ONLY Safari.app, usr/lib/dyld, sbin/launchd, System/Cryptexes/OS
  and the main cache file (line ~405 Walk) -> NOT bootable (no frameworks/daemons). So the phone also needs the System-volume
  files the boot reads. 7a41f7d: lazy-boot ipsw variant now resets atime, then lists every non-cache file read
  (out/read-files.txt, totals + top folders in summary). tools/ci-lazy-boot.sh (4bf2f74) running it (log
  tmp/ci-run-7a41f7d.txt). NEXT: total = that list + ~2 GB cache pieces vs the 3 GB phone; then phone install = that list
  (remote keep list) + lazy cache placeholders + cachefill started by Kernel.java before ikernel + -shell checkerboard.
- 2026-12-21 SLICE 3 PASSED, run 50858709266 (1f18902), screenshots viewed: lazy=ipsw (NO .full anywhere, every piece from
  `fwprep cachefill` -> Apple IPSW by range): CheckerBoard 55 s (vs 5 s with .full), MobileSafari 131 s, Apple tap 150 s ->
  apple.com FULLY LOADED (apple-later.png). 8041 fills, 0 fd races, 0 EFAULT, 0 filler errors, filler avg 46 ms / max 2054 ms
  per piece. Disk: 2005.4 MiB of pieces (lazy=on same boot: 2006.4 MiB). Network: 1995 MiB served, 3401 MiB fetched from
  Apple in 9284 range requests (AEA reads whole segments; ~1.7x over-fetch).
  NEXT: (a) cut over-fetch: cache AEA segments / use piece = AEA segment alignment, or prefetch neighbours; (b) slice 4 = app:
  run cachefill on the phone beside ikernel (APK build/scripts/build.sh), install with -remote-ipsw + -shell checkerboard and no
  cache files. Owner rule: phone build only after CI works (it does now for CheckerBoard+Safari+apple.com).
- 2026-12-21 SLICE 3 BUILT (not yet run on CI): kernel/lazycache.cpp fill(): when FILE.full is absent, fetch_from_filler
  asks <cache dir>/lazyfill.sock "fill <name> <off> <len>" -> "ok <len>"+bytes, pwrites into the piece under its flock
  (syscalls + anon mmap only; socket fd moved above kPrivate). NDK 30 aarch64 clang++ -fsyntax-only OK (x86 host can't build
  ikernel). tools/fwprep cachepiece.go `fwprep cachefill -remote-ipsw URL -work DIR -socket PATH`: opens the OS cryptex by
  range, main image table + code patches (raw main header in work/patchdir), HostOptions, preparePiece per request, logs each
  + totals every 100. Local socket test vs Apple: .03 piece 0 762 ms (first open), piece 100 16 ms, .25.dylddata 133 ms,
  bad name refused. lazy-boot.yml: matrix now checkerboard only + {lazy: ipsw}: deletes every .full, starts filler container
  on /data before boot, filler.log + "cache dir on disk" in summary.
  NEXT: read that run: apple.com loaded with lazy=ipsw? pieces served, IPSW MiB fetched, cache dir size, boot time vs lazy=on.
- 2026-12-21 SLICE 2 PASSED (box, tmp/cachepiece-work/check{,2,3}.log): preparePiece == whole-file preparation, 0 differing
  bytes, default AND all-on Options, 14 files: main, .01 .02 .03 .05 .11 .13 .20 .28 .44 .62 and the ONLY three files with slide
  info (.25/.54/.79.dylddata, 6 slide mappings each; found with `cachepiece-check -list`, headers only). Code patches covered
  (.03 x2, .11, .13). Image table (main 0x1c0, 4766 images) == 4 KiB scan in every file (26..512 images). Remote fetch for the
  check: 1666 range requests, ~497 MB (whole raw files, for the check only).
  NEXT = slice 3: a filler that serves pieces from the IPSW (cachepiece meta + preparePiece over the remote APFS file) to
  ikernel's lazycache instead of FILE.full (lazycache.cpp fill() currently copy_file_range from FILE.full), then CI boot
  with no local full cache: CheckerBoard + Safari + apple.com, report bytes fetched/stored.
- 2026-12-21 SLICE 2 started: tools/fwprep/cachepiece.go = preparePiece (one piece from the RAW file: slide v5 per page,
  tpidrro, rewriteImage sections from each image's load commands found via the main cache's image table at 0x1c0,
  emptySlotCheck/stubs with neighbour words read from raw, code patches) + `fwprep cachepiece-check -remote-ipsw URL -work DIR
  FILE...` (raw copy from Apple's IPSW, whole-file prepareCacheFile vs every 256 KiB piece, default and all-on Options, also
  compares image headers found by 4 KiB scan vs image table). vet + build pass (with-apfs.sh, -buildvcs=false). RUNNING on the
  box: tmp/cachepiece-work/check.log (main, .01, .20). NEXT: read it; 0 differing bytes = slice 2 pass.
- 2026-12-21 RUN 50854086408 (c206e7a) VERIFIED (screenshots viewed, tmp/lazy-boot-50854086408):
  * checkerboard + OUR ikernel + lazy=on: CheckerBoard 5 s, MobileSafari 47 s, Apple favorite tap at 56 s -> apple.com FULLY
    LOADED (apple.png/apple-later.png: "Last-minute gifts", iPhone section, address bar apple.com). No Home Screen.
    Pieces filled 1767.1 MiB (vs 2180 springboard), 167 jobs kept, 0 fd races, 0 EFAULT, no host faults.
    => problem A was only the earlier tap timing; problem B does NOT reproduce under CheckerBoard.
  * upstream ikernel control (lazy off, springboard): apple.com loaded too.
  * springboard + our ikernel: black screen, MobileSafari never ran (home settle 130 s, Safari tap at 136 s) - Home Screen
    path only, not the target; left open.
  Close-button tap (closex) changed nothing because the page was already apple.com (no Start Page card) - not a touch test.
  NEXT (big): slice 2/3 of docs/lazy-cache-plan.md = fill pieces from Apple's IPSW over HTTP instead of FILE.full, so the
  phone only stores what is touched (~1.8 GB for CheckerBoard+Safari+apple.com); then the phone build (-shell checkerboard).
- 2026-12-21 RUN 50851381048 (bea3d0a) VERIFIED: CheckerBoard boot: MobileSafari up at 75 s, Start Page drawn (real
  favicons), Apple-favorite tap at 102 s changed NOTHING (apple/apple-later shots identical to safari.png, clock 4:59 in all)
  -> problem A: touches not acting under CheckerBoard (or display frozen) - unverified which. Springboard boot: tap opened a
  page but BLANK (problem B, also seen in earlier runs). Only diff vs the pages-loading measure run 50520448459
  (idroid-safari.yml) that matters: that run booted UPSTREAM's image (ghcr.io/tiann/idroid:latest); our kernel/ differs from
  the v0.11.0 import only by lazycache + osenvironment. guest/idroid-dns IS provided in lazy-boot (release APK).
  c206e7a pushed: matrix adds {lazy off, springboard, boot upstream} (our fwprep root, upstream ikernel) as the blank-page
  control; CheckerBoard path taps the Start Page close button (0.888,0.164) + closex shot. Artifact names now end -ours/-upstream.
  NEXT: read that run: page in upstream and not ours -> our ikernel build; closex unchanged -> touch routing under CheckerBoard.
- 2026-12-21 (goal "do all") bea3d0a pushed: CheckerBoard path waits for the MobileSafari process before tapping Apple,
  extra apple-later shot, "MobileSafari ran" counts all ps-*.txt. Run 50837967887 facts: springboard apple.png = Safari
  window with BLANK page; its only host fault = MobileSafari "pc 0 lr 0 addr 0" (old pc 0x42a1cc gone); checkerboard boot
  had no host fault. com.apple.WebKi processes ran (3 springboard, 5 checkerboard); no WebKit errors in ikernel.log.
  ikernel in the image is stripped (Dockerfile strip /build/ikernel) -> host pcs need an unstripped gcc:14 rebuild.
  NEXT: read the bea3d0a lazy-boot run (does apple.com load under CheckerBoard?).
- 2026-12-21 RUN 50837967887 (d8b6220, in-place patch) VERIFIED: CheckerBoard started after 6 s and opened Safari by
  itself: shots/apple.png = Safari Start Page (Favorites Apple/Bing/Google/Yahoo, Privacy Report), no Home Screen, no
  Diagnostics. MobileSafari in ps-apple.txt. Workflow flaw: "safari" settle ended at 11 s on the boot-logo change (safari.png
  = Apple logo), so the Apple-favorite tap at 17 s landed before Safari was up and no page load was tried; the "MobileSafari
  ran" line reads only ps-safari.txt. Checkerboard boot cache filled 1978 MiB (Safari loaded).
  NEXT: workflow waits for MobileSafari process before tapping, then tap Apple favorite -> does apple.com load (known
  ikernel host fault pc 0x42a1cc may block it).
- 2026-12-21 RUN 50831595557 (b7ee24a) FAILED for checkerboard: CheckerBoard never started in 1203 s, no display
  ("brightness" never logged), MobileSafari did not run; springboard boot fine. ROOT CAUSE VERIFIED on the box: the
  patch rewrote CheckerBoard via writeFileAtomic = mode 0644 (local copy -rw-r--r-- vs Apple's -rwxrwxr-x), i.e. no
  execute bit -> launchd could not start it. FIX: patch written in place with WriteAt (mode/owner/inode/xattrs kept;
  local test: still -rwxrwxr-x same inode, 26 bytes, rerun no-op, with-apfs vet+test pass). lazy-boot now snaps the
  process list ("noshell") when the shell never starts. NEXT: read the lazy-boot run for this fix commit.
- 2026-12-21 RUN 50828760000 (e2ef4e4, shorter CheckerBoard keep list) VERIFIED (tmp/lazy-boot-50828760000): both boots
  success; checkerboard kept 167 jobs (removed 1217), pieces filled 1485.9 MiB (was 1982); springboard kept 178, 2197 MiB.
- 2026-12-21 REA on CheckerBoard (rea/checkerboard, retained session, evidence 0209-0232) VERIFIED: the primary app is
  hard-wired. CBAppManager -primaryAppBundleID 0x100019870 returns the constant CFString "com.apple.Diagnostics"
  (struct file/vm offset 0xae270; chars 0x9c193). -init 0x1000196e8: whitelist = {primaryAppBundleID}, prefixes =
  {com.apple.DiagnosticsService.}; -systemService:handleOpenApplicationRequest: 0x10001afd8 refuses any bundle id not in
  the whitelist (so iDroid's own openApplicationWithBundleID helpers cannot open Safari under CheckerBoard).
  -application:didFinishLaunching 0x100014030 auto-launches only if CBUtilities +wasRemoteSetupPerformed 0x10001d4e0 =
  NSUserDefaults boolForKey "remoteSetupCompleted" (domain com.apple.CheckerBoard, job runs as mobile):
  launchPrimaryApp -> push CBEndgameViewController -> -viewDidLoad 0x100021ad8 -> -showPrimaryApp 0x100021b88 ->
  launchAppWithBundleID:suspended:0 native:1 (FBWorkspaceEvent "FBSystemService-OpenApplicationRequest"). The
  remote-setup dispatch block 0x1000145ec only refreshes CBWiFiManager. No "mobilesafari" string exists in CheckerBoard.
  BUILT (fwprep justSafariCheckerBoardOpensSafari, -shell checkerboard only): writes "com.apple.mobilesafari" into the
  zero header padding (0x2d48..0x2e98, after sizeofcmds 0x2d28) at 0x2d50, repoints the CFString's string rebase
  (fixup format 12 ARM64E_USERLAND24, target = image offset; Apple fixup-chains.h) keeping next=2, length 21->22, and
  writes private/var/mobile/Library/Preferences/com.apple.CheckerBoard.plist {remoteSetupCompleted: true}. Every byte
  checked first; rerun = no-op. ikernel hashes only the CodeDirectory (kernel/codesign.cpp), not pages.
  VERIFIED locally on the real 24B156 binary: 26 bytes changed, pointer 0x10000000002d50, length 0x16, plist written,
  ./with-apfs.sh vet + test pass (note: plain `go test` fails, apfs.Xattr comes from with-apfs.sh's patched go-apfs).
  UNVERIFIED until CI: that CheckerBoard then opens Safari and that the page loads. lazy-boot.yml checkerboard path now
  settles/snaps "safari", taps the Apple favorite, snaps "apple".
  NEXT: read the lazy-boot run for this commit (shots safari.png/apple.png, "MobileSafari ran", pieces MiB).
- 2026-12-21 OWNER: "first find a way to skip the home screen". VERIFIED from Apple's 24B156 launchd.plist (fetched by
  fwprep -remote-extra System/Library/xpc/launchd.plist, tmp/js-shells/root2): com.apple.SpringBoard has
  LimitLoadFromHardware osenvironment [device-recovery, diagnostics]; com.apple.checkerboard (Applications/CheckerBoard.app,
  a FrontBoard system shell: frontboard.systemappservices/workspace, PurpleSystemAppPort) + checkerboardd are
  LimitLoadToHardware [diagnostics]; only other osenv-excluded job in diagnostics: com.apple.logd. ClarityBoard
  (_LimitLoadToClarityMode) is the Assistive Access shell (as heavy as SpringBoard: bulletinboard/notifications/siri).
  ikernel answered hw.osenvironment "" (bsd_sysctl.cpp) -> now read from /System/Library/Caches/idroid/osenvironment
  (394a47d). CheckerBoard strings: BootIntent/CBBootIntentManager, "automatically launch the primary app", primary app =
  com.apple.Diagnostics (UNVERIFIED how the bundle id is chosen; needs REA on CheckerBoard, binary at
  tmp/js-shells/root3/Applications/CheckerBoard.app/CheckerBoard, 958 KB). UNVERIFIED: that launchd reads the sysctl
  (not the device tree) for osenvironment - the run records which shell started.
  RUN 50817604109 (394a47d) VERIFIED (tmp/lazy-boot-50817604109): with the osenvironment file iOS started CheckerBoard
  (no SpringBoard), "hw.osenvironment is diagnostics" logged, screen = CheckerBoard "Diagnostics & Repair" page with
  Exit button (shell-later.png). Gains so far small: 152-164 process names vs 166; 1982 MiB pieces vs 2167 MiB.
  Gone: SpringBoard, Spotlight, logd(+helper), budd, installcoordinationd, PhotosFileProvider, WidgetRenderer.
  STILL RUNNING in both: ~45 widget extensions (*Widget*), chronod, PosterBoard, liveactivitiesd, etc. = the
  just-Safari keep list (justsafari_keep.go) was taken from a SpringBoard boot; with CheckerBoard they serve nothing.
  NEXT: (1) a CheckerBoard keep list without widgets/PosterBoard/chronod; (2) REA CheckerBoard's primary-app choice
  (CBBootIntentManager / com.apple.Diagnostics) so it opens Safari.
- 2026-12-21 SLICE 1 BUILT (branch lazy-cache): kernel/lazycache.{h,cpp} = lazy cache files. FILE.pieces/<n> = 1 MiB
  piece files, empty until touched; every mapping = one mmap per piece, so touching an empty piece = SIGBUS (read past
  EOF), signals.cpp fills it in place (slice 1 source: FILE.full) and the instruction retries; all processes see the
  fill (same inode). Chosen over PROT_NONE because guest mprotect/fork/exec need no changes. Hooks: loader.cpp
  (map_cache_file/reset_and_map_shared_cache/map_shared_cache, is_cache_file skips .full/.pieces), prefill before
  ikernel's own guest copies (copy_in/copy_out, read/write_guest_bytes, mig remote read, signals read_guest),
  EFAULT note in the 3 host() helpers. VERIFIED: Android arm64 ikernel compiles (NDK 29.0.14206865, scripts/build.sh);
  bionic declares copy_file_range only from API 34, so the raw syscall is used. Workflow .github/workflows/lazy-boot.yml:
  our image, full install, lazy=on vs lazy=off, SpringBoard + Safari + apple.com, pieces.txt/summary.txt.
  RUN 50800816084: BOTH on and off failed the same way (launchd host fault at 0x18045d000). VERIFIED cause
  (ikernel.log + install.go:384): my 2026-12-20 "keep only Safari/dyld/launchd/main cache" Walk ran on EVERY install,
  deleting the subcaches and the root markers, so docker/entrypoint.sh saw "rootfs not initialized", re-downloaded
  and reinstalled at boot (wiping the lazy conversion: 0 lazy lines). Fix: that Walk only when -remote-ipsw. Workflow
  now checks markers + cache count after install and flags a boot-time reinstall. Lazy code itself NOT yet exercised.
  RUN 50803897189 (83c91c3), VERIFIED from artifacts (tmp/lazy-boot-50803897189): lazy=on and lazy=off behave the
  same. Both: SpringBoard after 5 s, Home Screen drawn (home.png), MobileSafari process ran, and BOTH end back on the
  Home Screen in apple.png (lazy=on safari.png is all black). So Safari not staying open is NOT the lazy cache: the
  control does it too (open item; run 50418455482 with upstream's image did load apple.com).
  Lazy numbers: 82 lazy files (5959 MiB); 3278 pieces filled = 3240 MiB on disk; 2886 by faults, 392 by ikernel's own
  reads (pc 0). By kind: text 2427, data 523, linkedit 174, readonly 154. Hot fault pcs: 0x18041aac8 (566 fills),
  0x180417068 (468), 0x1804170e0 (174) = a few cache functions sweep many pieces. EFAULT notes 0.
  Open items: "copying .07 piece 52 failed: Bad file descriptor" (once); "SIGBUS at 0x1dea52068 (pc = addr) in .23
  piece 102, which is full" (twice, that process then died).
  CONCLUSION: the mechanism boots iOS, but a full Home Screen boot touches 3.2 GB at 1 MiB granularity: too big for
  3 GB. LATER 2026-12-21: hot pcs NAMED (iPhone14,7 main cache image table + iPhone17,1 a2s, same library bases):
  libobjc prepareMethodLists (566 fills), map_images_nolock (642), load_categories_nolock (88); dyld GenericTrie::find
  and header reads = per-library start-up reads, each pulling a whole piece. BUG FOUND+FIXED bb35a86: piece fds were
  low numbers shared with guest fds (close/dup2 race -> EBADF / writes to another file -> MobileSafari pid 208 and
  AdaptiveMusicControl SIGBUS); now moved to >= fileport::kPrivate + inode check. Piece size per file
  (FILE.pieces/size); lazy-boot now 256 KiB. Control-run Safari was killed by runningboardd (signal 9): separate issue.
  RUN 50814020729 on bb35a86, VERIFIED (tmp/lazy-boot-50814020729): lazy=on has 0 lazycache errors, 0 fd races,
  0 guest faults; 256 KiB pieces: 9021 filled = 2230 MiB (was 3240 MiB at 1 MiB) for Home Screen + Safari.
  apple.png (lazy=on) shows Safari's own window (bookmarks panel, bottom bar) but a blank page. BOTH on and off
  log the same MobileSafari "host fault signal 11 pc 0x42a1cc addr 0x60001000" (ikernel's own code, host frame
  0x42ebb4) = the page-load failure is in our ikernel build, independent of lazy (upstream image loaded apple.com in
  run 50418455482). NEXT: (a) symbolize pc 0x42a1cc / 0x42ebb4 in our Linux ikernel build (unstripped, from the
  Dockerfile builder stage) and compare with upstream; (b) Safari-only boot (no Home Screen) to cut the 2.2 GB.
  OLD NEXT: (1) name the hot pcs (done) and the two open items (done);
  (2) smaller pieces / Safari-only boot (no Home Screen) to cut the touched set. NOT on the phone.
- 2026-12-21 OWNER: "Do" the rewrite (lazy shared cache) + consider Safari engine alone in our browser. Plan: docs/lazy-cache-plan.md
  (design, unknowns U1-U4, slices 1-4). NEXT: slice 1 = ikernel lazy mapping (PROT_NONE chunks + SIGSEGV fill from a full
  local copy), boot on the arm runner to SpringBoard.
- 2026-12-20 END OF SESSION (latest, supersedes the lines below): v0.11.0.33 = setup fetches only Safari.app+dyld+launchd+main cache
  (15.4 MB from Apple IPSW by HTTP Range, CI-verified); phone boot stopped before launchd (missing System/Cryptexes/OS link;
  fixed in 4d149b7, built but NOT handed out). DECISION FACT: SpringBoard+Safari read 83/85 cache files = 6.25 GB on disk,
  so no whole-file install fits a 3 GB phone. Only path: B = ikernel fetches cache pages from the IPSW on first touch.
  NEXT: research B in kernel/loader.cpp + memobj on_remote_fault (lazy-fill precedent); find App Lock key (com.apple.app.lock)
  in SpringBoard/ManagedConfiguration binaries pulled from the IPSW. No builds until that plan is complete and checked.
- Goal (owner 2026-12-19): installable app = iDroid booting iOS with only what Safari needs; own public repo.
- DONE: repo IvanChanPing/just-safari (PUBLIC) = iDroid v0.11.0 + 7f8c4b1 (fwprep trim justsafari.go + keep list,
  rename to "Just Safari"/com.ivanchanping.justsafari, compass icon + boot picture, CI build.yml + idroid-safari.yml).
  Secrets JUSTSAFARI_KEYSTORE/KS_PASS set; key /root/.config/keystores/just-safari.keystore (SHA-256 DC:9C:84:50:...:F0:E8).
  Old branch idroid-just-safari deleted from iosmaps-rea-macos (moved here).
- Run 50513956535 FAILED in fwprep tests: go:embed found no just-safari-keep.txt (with-apfs.sh copies only go.mod/go.sum/*.go/aea).
  Fixed d7b76d1: list now tools/fwprep/justsafari_keep.go (raw string). Rebuild running (watcher bpfp9iyfy).
- Run 50514119659 GREEN (fwprep vet+tests ok incl. TestJustSafariTrim; APK pkg com.ivanchanping.justsafari, label Just Safari,
  launcher dev.idroid.panel.MainActivity, signer dc9c8450...f0e8, 14 native libs). Release v0.11.0.2 (Latest).
- NEXT: owner installs on phone (UNVERIFIED on device). Phone logs: Settings > Feedback and diagnostics > Share logs.
- 2026-12-19 OWNER: no 10.8 GB download; app must fetch only what Safari needs; plan + "why is this plan bad" first.
  VERIFIED (source read): iDroid downloads 4 IPSW members by HTTP range (FirmwareDownload.java): system image
  141-10327-223.dmg.aea (8.39 GB), OS cryptex 141-09773-235.dmg.aea (2.42 GB, the dyld shared cache), App cryptex
  (16 MB, Safari settings pane + daemons), device tree. fwprep openImageSource(path, io.ReaderAt, size) reads AEA
  images in place; aea.Reader indexes cluster headers only and decrypts only requested segments; cache .symbols/.atlas/
  .map already discarded. => a ranged-HTTP ReaderAt can feed fwprep so only APFS metadata + chosen files are fetched.
  PLAN v2 (in chat 2026-12-19): measure Safari's real file set on CI -> fwprep 'install -only list' from ranged reader ->
  app iOS-only + no full download -> CI boot test of the partial root -> phone. NEXT: owner go-ahead for step 1 (measure).
  PLAN v3 (critique of v2, 2026-12-19): build a RANGE MANIFEST on CI (file list from trace + static Mach-O dependency
  closure -> exact AEA segments + APFS metadata -> byte ranges in Apple's IPSW); prove on CI by fetching only those
  ranges into a sparse file and booting (a missing segment fails AEA check loudly, image.go archiveReader comment);
  phone app downloads only the manifest ranges with the existing resumable downloader. UNVERIFIED: AEA cluster/segment
  size, fatrace on arm runner, whether dyld needs every subcache, auto-open Safari, on-demand missing-file fetch.
- 2026-12-19 OWNER: "measure and record first, then redo the plan on the new info".
  Workflow idroid-safari.yml app=measure (9a9b469): all-files.txt.gz inventory, atime reset to 0 (relatime -> next read
  updates), self-check line in mount.txt, Safari session typing wikipedia/youtube/nytimes/google on iOS's own keyboard
  (key coords from run 50423605021 bar-tip-closed.png), read-files.txt + read-summary.txt. Run 50520448459, watcher in bg,
  artifacts -> /mnt/HC_Volume_105518598/tmp/js-measure-50520448459. AEA segment size: header is encrypted (needs Apple key
  server key via fwprep aea pkg) -> measure in the next CI step, not on the box (no compiles here).
  NEXT: read summary, view m-*.png shots, then rewrite the plan from the numbers.

## Log
### 2026-12-19
- VERIFIED: aapt2 --rename-manifest-package keeps relative class names on the ORIGINAL package (AOSP
  tools/aapt2/link/ManifestFixer.cpp RenameManifestPackage -> FullyQualifyClassName(original_package)); app manifest has no
  activity-alias (the one case it skips).
- Build = official iDroid-v0.11.0.apk with manifest/resources/classes.dex/libfwprep.so replaced (no native rebuilds).
- iDroid's tests use tiny fake job tables -> trim disabled in their TestMain (justSafariEnabled=false); own TestJustSafariTrim.
- RISKS (unverified): keep list was measured on a GitHub runner (CPU drawing, older iDroid image), not on a phone with GPU
  and not with v0.11.0's fwprep; a phone-only daemon could be trimmed -> boot/feature failure. Report file
  System/Library/xpc/.launchd.justsafari lists what was removed.
- 2026-12-19 TIMING (screenshots of run 50423605021 viewed + md5 per frame): Home Screen already up in first.png (60 s after container start); Safari fully open by safari-1 (<=30 s, frames 1-6 identical); apple.com fully drawn by page-1 (<=30 s). Real work ~2-3 min; the 21.5 min boot step was my fixed sleeps (boot_minutes 15 + 30 s per shot). Next runs: wait-until-screen-settles instead of fixed sleeps.
- 2026-12-19 bcc2b1a: all fixed sleeps replaced by settle()/waithome() (SpringBoard in /proc + screen settled; panel polled every 5 s). Current measure run 50520448459 still on old timers (left to finish); next run uses the new ones (untested until then).
- 2026-12-19 MEASURE RESULT run 50520448459 (VERIFIED: self-check atime moved; 4 sites loaded, shots viewed: wikipedia, youtube, nytimes, google sign-in page).
  installed 263,716 files 21.62 GB (OS cryptex 6.39 GB, system 15.23 GB). READ during boot+Safari: 10,203 files 8.37 GB whole-file sizes
  (OS cryptex 6.26 GB = shared cache 83/85 files 6.25 GB; system volume 2.11 GB incl private/var 0.55 GB (preinstalled app binaries
  Maps/Freeform/Music...), System/Library 1.15 GB (PrivateFrameworks 0.49, Fonts 0.27 incl AppleColorEmoji-160px 139 MB)). First read
  after Safari opened: 420 files 0.32 GB. Written by iOS: 4,163 files 0.69 GB. Download images are compressed (system 8.39 GB vs 15.23
  installed, cryptex 2.42 vs 6.39) -> ESTIMATE ~3.5 GB of 10.8 GB (unverified ratio). atime = file touched, not bytes touched:
  next measure page-level with fincore + AEA segment size. Artifacts /mnt/HC_Volume_105518598/tmp/js-measure-50520448459.
- 2026-12-19 measure2 run 50523996681 (89615e2): first run with settle()/waithome(); adds AEA segment layout (aea/segment_info_test.go on the real IPSW) -> out/aea.txt, and page-level residency (drop_caches before boot, fincore after) -> out/resident.txt + read-summary 'in memory'. Watcher in bg. NEXT: read results, then plan step 2 (exact byte ranges).
- 2026-12-19 measure2 50523996681: timers -> panel 8 s, Home 48 s, Safari 13 s; pages with animation/caret never settled (hit 180 s cap); AEA test failed vet (GetPrivateKey returns map[string]PrivateKey, aea.go:114 - my bug); fincore missing on arm runner. Fixed a3731cd: map loop, apt util-linux-extra (3-search receipt: fincore ships in util-linux-extra, noble arm64 on launchpad), caps 45 s pages / 6 s bar. measure3 run 50526493622, watcher in bg.
- 2026-12-19 measure3 50526493622 VERIFIED: boot step 8.1 min (was 21.5); Home 85 s, Safari 17 s, pages <=47 s (cap 45). AEA both images: segment 1 MiB, 256 segs/cluster (256 MiB). System image: archive 8.39 GB -> volume 9.73 GB (files then decmpfs-unpacked to 15.23 GB); OS cryptex 2.42 GB -> 6.31 GB. Read (whole files) 8.07 GB; IN MEMORY after session (fincore) 2.69 GB: cryptex 1.99/6.25, system 0.70/1.81. Gap: read-files.txt paths with spaces truncated by awk $4 (few files). Whole-file install needs ~all of cryptex (2.42 GB dl) + system files read (1.81 GB unpacked) => est 3.5-4 GB; page-level lazy loading would be ~1-1.5 GB but needs on-demand fetch inside iDroid core (unresearched).
- 2026-12-19 OWNER asked "why is plan A wrong". Critique (A = download only whole files seen read in measure3):
  (1) file list comes from ONE GitHub-runner session (software drawing, 4 sites) - phone draws with its GPU and uses other files;
  (2) no safety net - any file outside the list (video, PDF, other languages/emoji, downloads, share sheet) = crash, fix needs new download;
  (3) the shared code library (2.42 GB) is downloaded whole although only 1.99 of 6.25 GB unpacked was used - A barely shrinks the biggest part;
  (4) 3.5-4 GB is a guess (compression ratio, file fragments across 1 MiB blocks, APFS metadata not counted);
  (5) copies boot waste instead of removing it (Maps/Freeform/Music binaries 0.55 GB, 139 MB emoji font read at boot);
  (6) dropped v3's static dependency check (the code each program links to) - trace only;
  (7) unknown whether iOS/iDroid checks the sealed system volume against a partial copy;
  (8) I chose A over B only because B was unresearched - should research how iDroid serves files to iOS first.
  NEXT: owner decision; proposed order = research B's hook point in iDroid + find why boot opens Maps/Music/emoji, then re-plan.
- 2026-12-19 RESEARCH for plan B (owner "ye, use scripts and existing tools"). VERIFIED (source + measure3 data):
  * ikernel answers every iOS syscall; guest "/" = a plain host folder; all paths go through kernel/path.cpp resolve_impl
    (ILOG kPath "path X -> Y"), opens in bsd.cpp:984 ("open X -> fd"). No APFS seal: iOS reads a host folder (critique 7 resolved).
  * Shared cache: loader.cpp map_shared_cache mmaps each subcache MAP_PRIVATE from the PREPARED copy; fwprep install rebases each
    subcache + rewrites instructions + cache.go UUID patches on the phone -> a lazily fetched cache page must get the same
    per-page rebase/rewrite before use (risk: any patch spanning pages).
  * Fault hook precedent: signals.cpp SIGSEGV -> memobj::on_remote_fault "lazily realize" memory on first touch -> same
    pattern can fill a missing cache/file page (PROT_NONE until fetched). No userfaultfd in ikernel.
  * Existing trace tool: ikernel --log path --only <prog> (main.cpp:124/226), passed via files/ikernel.args / CI args.
  * fwprep reads APFS with github.com/blacktop/go-apfs v1.0.34 (image.go, `fwprep ls`) -> file extents -> AEA 1 MiB segments mappable.
  * vmtouch is packaged for noble arm64 (packages.ubuntu.com) -> exact per-page residency map on CI.
  * measure3 resident vs "read": Maps binary 0.13 of 31.8 MB, Freeform 0.13 of 30.3, Music 1.49 of 23.9, emoji font 0.26 of 139 MB,
    MusicWidgets 8.5 of 8.5, Maps Assets.car 8.3 of 45.9. App binaries touched at boot+8..9 s all within 1 s (all-app scan,
    reader process unverified); emoji font at boot+161 s = while typing the first address (keyboard; reader unverified).
    => whole-file plan A overcounts badly; removing Maps/Music saves ~10 MB resident, not 0.55 GB.
  NEXT (proposed to owner): measure4 = vmtouch -v page maps + go-apfs test mapping resident pages -> AEA segments -> exact B download
  size; ikernel --log path --only for SpringBoard/keyboard to confirm readers. Then B design: fetch-on-touch in ikernel fault/open path.
- 2026-12-19 OWNER: stop guess-runs; research HOW to solve, then HOW to research, then the research. Done (no runs, no code):
  docs/lazy-download-research.md (sources in /mnt/HC_Volume_105518598/tmp/js-research). Prior art (SOCI, eStargz, IncFS,
  BAFFS paper) = index + prefetch measured working set + fetch-on-first-use + cache + full fallback; trace-and-delete
  (plan A) is the debloater pattern that fails. VERIFIED: AEA segments independently decryptable (reader.go); cache
  rewrite per page (cache.go applySlideV5); userfaultfd denied to app domains (AOSP sepolicy userfaultfd_use only
  zygote/app_zygote + neverallow); ikernel SIGSEGV lazy-fill precedent. Open: O1 segment count of working set,
  O2 ~45 direct opens coverage, O3 AppFuse mmap, O4 offline policy (owner).
  NEXT: owner reviews the research doc; nothing runs until agreed.
- 2026-12-19 OWNER: "research how to plan it". Done: docs/lazy-download-research.md section 6 (Boehm spiral SEI report,
  Design Docs at Google, risk register + walking skeleton lecture, spike). Procedure: design doc -> scored risk register
  -> spikes for technical unknowns -> riskiest-first cycles with owner review -> walking skeleton first build.
  NEXT: owner decides whether to write the design doc + risk register now.
- 2026-12-19 OWNER: target "under 1 GB, as small as possible"; "Do". Self-critique of the plan said: answer O1 (does
  page-level fetching get under 1 GB?) first. Built the measurement: tools/fwprep/download_measure_test.go (mincore per
  file read during the session -> same byte ranges read from Apple's IPSW via HTTP Range through parseLocalIPSW +
  archiveKey + aea.NewReader + go-apfs, recorder counts every fetched byte incl. AEA headers + APFS metadata) +
  idroid-safari.yml step before "Files iOS read". Contract facts read first: go-apfs v1.0.34 File.ReadAt reads only needed
  extents / 64 KiB chunks (reader.go extentReader, compressedReader); x/sys has NO Linux Mincore wrapper (only
  SYS_MINCORE) -> raw syscall; preinstalled apps live in image at private/var/staged_system_apps (data.go stageSystemApps).
  Offline question from owner still unanswered.
  RUNNING: measure4 run 50547577873 (f4436a4) + Build 50547569670; watcher bg -> /mnt/HC_Volume_105518598/tmp/js-measure-50547577873 (download.txt). NEXT: read download.txt; < 1 GB? decides plan B.
- 2026-12-19 RESULT measure4 run 50547577873 (Build 50547569670 green, test compiled): TestDownloadMeasure PASS 236 s.
  VERIFIED (out/download.txt in /mnt/HC_Volume_105518598/tmp/js-measure-50547577873): iOS used 9,859 files, 2.689 GB in
  memory (OS cryptex 1.995, system 0.694; incl. read-ahead). Fetching exactly those bytes from Apple's IPSW by range =
  2.580 GB in 5,085 requests (cryptex AEA 1.343 GB, system AEA 1.237 GB) + App cryptex 0.017 = 2.597 GB first download.
  => page-level fetch-on-first-use of what this session used does NOT reach the < 1 GB target (2.6x over).
  Biggest: shared-cache .dylddata subcaches nearly fully in memory (25: 197/229 MB, 54: 177/221, 79: 116/171,
  26.dyldreadonly 130/197); text subcaches 20-114 MB of 131 each; SFSymbols Assets.car 45 MB; locationd 40 MB;
  ja/ko tokenizers 19+11+8 MB; identityservicesd 16, bluetoothd 13. Download list saved: download-ranges.txt.
  OPEN (hypotheses, unverified): why .dylddata is ~86% resident (ikernel/dyld touching whole data mappings?); how much
  is kernel read-ahead; which trimmed-in daemons (locationd, bluetoothd, identityservicesd, tokenizers) Safari needs.
  NEXT: owner decision on direction (see chat).

### 2026-12-20 20:15 UTC — Claude takeover (owner: separate branch, check Codex 01a29163 regularly)
- Codex works on branch codex/just-safari-app-20261220 (worktree agent-work/worktrees/just-safari-app-20261220), still running.
  Its state (from its rollout): selective install ~3.5 GB from Apple, 3.71 GB before launch, 4.35 GB after browsing (5 sites, GitHub ARM64
  Linux guest); compressed shared cache (kernel/safari_pager.cpp, zstd seekable 256 KiB frames, memfd backing, SIGSEGV fill);
  box-prepared root streamed as 834 x 4 MiB AES-GCM chunks with resume (tools/safari_box.py); launcher UI test on GitHub x86 emulator.
- VERIFIED owner phone failure (screenshot in Codex rollout 19:30, copy tmp/js-claude/shot3.jpg): "data volume: newfs_apfs did not
  format disk0s1 (signal: segmentation fault): ikernel: cpu_topo: 8 CPUs (6 P, 2 E)". Same step passed on GitHub ARM64 Linux.
  newfs runs as pid 100 (main.cpp:365) -> Codex's init_software_surfaces NOT involved. Cache is already packed when it runs
  (install.go: cryptex step before data step) -> safari_pager active.
- HYPOTHESIS (unverified, from reading): pager failure path is silent - expose() returns false on mprotect/fetch failure with no
  log (safari_pager.cpp:246, fetch timeout :113) -> fault goes to guest -> newfs dies by SIGSEGV. Android-only causes to check:
  SELinux/seccomp on memfd exec mapping, 39-bit VA. Needs real data, not more guesses.
- 3rd-party sources (not GitHub docs): ubuntu-24.04-arm runners have no /dev/kvm -> no accelerated ARM64 Android emulator on
  GitHub; GitHub x86 emulator cannot run ikernel (ARM64 native). Redroid forbidden by owner.
- NEXT: owner decision on how to get the crash's real cause (see chat), then fix on branch claude/just-safari-*.
- 2026-12-20 20:12 OWNER chose: auto-upload crash report from phone. Branch claude/just-safari-crashinfo (worktree
  agent-work/worktrees/just-safari-claude, from Codex 62674d8), commit 62f3ad9: ikernel stage markers for single programs
  ("ikernel: start: kernel ready" / "handlers ready"), "shared cache packed=N", pager logs every failure path + first 6 faults per
  process; fwprep data.go writes full newfs_apfs output to fwprep.log; FirmwareInstall.sendFailureReport posts fwprep.log tail
  (256 KiB) to https://204-168-163-118.sslip.io/imelog/just-safari-setup (sink probed: HTTP 200). Read with:
  grep -A400 'imelog/just-safari-setup' /mnt/HC_Volume_105518598/agent-work/diagnostics/phone-ai/imelog.log
  Build run 50674073126 (watcher bywkg17vn). NEXT: publish APK (verify signer dc9c8450...), owner taps Set up Safari once, read report.
  Reading logic: no "kernel ready" -> died in early init; "handlers ready" but no crash_report -> died in pager handler (last
  "safari-pager fault" line names addr/frame); crash_report lines -> guest fault with pc/addr.
- 2026-12-20 20:45 OWNER: "make it work on my phone, forget GitHub" (GitHub = compile only now) + "still doesn't pick up where it left
  off when killed in background". VERIFIED (code read): DownloadService returned START_NOT_STICKY everywhere; SetupActivity restarted a
  stream only via Resume tap + code dialog (comment "Reopening the page alone never starts a transfer"); safari_box.go receiver already
  skips saved chunks. Research receipt: FGS bg-start exemption "user turns off battery optimizations"; UIDT retries only non-low-memory
  stops; START_REDELIVER_INTENT re-delivers the intent until stopSelf (android-developers blog 2010).
  FIX a243cea: box stream returns START_REDELIVER_INTENT (intent carries setupCode), null intent -> stop, onResume auto-resumes when
  prefs stream{code, auto} set and not FAILED in-process, PAUSE clears auto, redelivered start posts ApplicationExitInfo to
  /imelog/just-safari-setup. Build run 50674915957 -> publish trackers/static/just-safari-claude-a243cea.apk (watcher boemdikao).
  UNVERIFIED on phone. NEXT: owner installs, starts Stream Safari; read imelog for restart/exit reasons and the newfs crash report.
- 2026-12-20 20:55 PUBLISHED https://204-168-163-118.sslip.io/trackers/static/just-safari-claude-a243cea.apk (run 50674915957 green, signer dc9c8450...f0e8 matches, sha256 4551db2e... served copy identical). NEXT: owner installs + Stream Safari; read imelog just-safari-setup.
- 2026-12-20 setup code file: /mnt/HC_Volume_105518598/agent-work/Codex/2026-10-29-read-this-chat-gpt-ses-https/safari-preflight/box24/private-code (22 chars, from Codex safari_box.py run 19:2x)
- 2026-12-20 OWNER: doesn't think further digging will find anything that works; work on <1 GB stopped. Standing facts: lazy fetch of used bytes = 2.6 GB (measured); app today = 10.8 GB. NEXT: owner decides (accept ~2.6 GB lazy design, or park).
- 2026-12-20 20:42 VERIFIED (Caddy access.log): owner phone 72.80.155.18 installed a243cea (20:26), stream fetched index + chunks 1-5 at
  0.5-2 MB/s (2-8 s per 4 MiB) 20:30:36-20:31:06, chunk 6 ended at 2,195,456 of 4,194,332 bytes 20:31:08, then NO requests and no open
  TCP connection to :443 (ss). No failure report and no restart report in imelog. Box egress idle (~50 KB/s, sar), Caddy file_server
  no rate limit -> box is not the bottleneck. Owner: "only streaming a few kb/s", will not phone-test now.
  HYPOTHESIS (unverified): app process frozen in background (no FGS granted, or FGS type limits) -> socket stalls, no exit -> neither
  failure (2-min client timeout never fires while frozen) nor redelivery report. Needs phone-side heartbeat to confirm.
  Off-phone tools available: Codex x86 builds safari-preflight/box24/{receive,prep} (box receiver already proven 834/834 chunks).
- 2026-12-20 20:45 OWNER: declined UIDT+heartbeat build; stopped both download paths (box stream + Apple ranges) as too slow and force-closed the app. Saved chunks stay in files/root.box. Waiting for owner direction.
- 2026-12-20 20:50 PARKED by owner: no phone testing, no off-phone ARM64 Android available -> no further untested changes. Untested on phone: a243cea (crash report + resume). Open: newfs_apfs segfault cause, stream stall after chunk 6 (20:31:08), download speed. Resume only when a test route exists.
- 2026-12-20 CORRECTION (owner): the 2.6 GB is everything resident during the session (all ~140 kept daemons + SpringBoard + keyboard + iDroid), NOT what Safari needs. Safari's own need was never measured (would need per-process attribution, e.g. ikernel --log path --only for Safari/WebKit processes + their dylib closure). The '<1 GB impossible' conclusion is NOT supported. Work stopped by owner.
- 2026-12-20 OWNER ORDER: one line in tools/fwprep/install.go (before step done) deletes every installed file except MobileSafari.app, usr/lib/dyld and the main shared-cache file dyld_shared_cache_arm64e. Known: app checks root/sbin/launchd (Kernel.java:66) so it will treat iOS as not installed. Shipped via Build.
- 2026-12-20 OWNER: also keep sbin/launchd (same line).
- 2026-12-20 OWNER: add the logging: Kernel.sendLog posts ikernel.log tail to /imelog/just-safari-boot when iOS exits unexpectedly, fwprep.log tail to /imelog/just-safari-setup on setup failure (same sink as 62f3ad9 on claude branch). Read: grep -A400 'imelog/just-safari' /mnt/HC_Volume_105518598/agent-work/diagnostics/phone-ai/imelog.log
- 2026-12-20 21:20 OWNER OK'd ARM64 Android via Cuttlefish on free GitHub x86 runner (no account/card). Facts read this session: aosp_cf_arm64_phone-trunk_staging-userdebug latest on aosp-main = build 10449138 (Android 13, API 33, 2023-07-06), img zip + cvd-host_package downloadable anonymously from ci.android.com/builds/submitted/<bid>/<tgt>/latest/raw/<file>; androidbuild-pa API needs a key (403); Cuttlefish non-native QEMU support since d7060937b (2021); host packages from apt us-apt.pkg.dev android-cuttlefish. qemu-user cannot run ikernel (QEMU linux-user returns EINVAL for PR_SET_SECCOMP). Workflow .github/workflows/cuttlefish-arm64.yml (push-triggered, commit 519d395), run 50679127544, watcher bg. NEXT: read boot.txt/launch.txt/screen.png.
- 2026-12-20 21:06 VERIFIED (run 50679926510): GitHub ubuntu-24.04-arm = Hyper-V VM, kernel 7.0.0-1020-azure, 4 cores 15 GB, NO /dev/kvm, dmesg 'kvm [1]: HYP mode not available' -> no accelerated ARM64 Android there; CPU has paca/pacg/sve2. ARM-host emulator = software only, like x86.
- 2026-12-20 OWNER: new test phone has 3 GB free -> no full download. Chose "A then B": A = setup fetches only the kept
  files (~10 MB: Safari.app 7.4 MB/76 files, dyld 1.45 MB, launchd 0.64 MB, main cache 0.8 MB, from all-files.txt.gz of
  run 50520448459); B = fetch-on-demand in ikernel (needed for Safari to actually run in 3 GB; unresearched).
  A built: remoteipsw.go + install.go -remote-ipsw; Java DownloadService/FirmwareInstall/Setup/strings; CI check in build.yml.
  VERIFIED from code: makeDisk runs firmware /sbin/newfs_apfs under ikernel (needs subcaches) -> skipped in remote mode;
  ikernel tolerates a missing disks/disk0s1 ("a disk without an image exists but cannot be opened", kernel/bsd.cpp:144);
  saveRestoreFiles reads subcaches -> remote uses patchMainCache. Remote compile/run UNVERIFIED until CI.
  NEXT: CI run result (remote install step output: requests/bytes, file list) -> release -> owner taps iOS 27.2.1 + Start.
  Then B: research on-demand fetch (ikernel SIGSEGV lazy-fill precedent memobj::on_remote_fault; no userfaultfd for apps).
- 2026-12-20 VERIFIED CI run 50681333358 (80f0a2f) green: remote install vs real Apple IPSW on the arm runner fetched
  140 requests / 15,412,874 bytes in ~4 s; root 9.4 MB, 61 files (dyld 1,446,480; launchd 639,568; main cache 802,816;
  58 Safari files); Safari from private/var/staged_system_apps, staged as com.apple.mobilesafari. Release v0.11.0.33 (Latest).
  Phone run UNVERIFIED. NEXT: owner installs v0.11.0.33 -> read imelog just-safari-boot / just-safari-setup; then research B.
- 2026-12-20 21:34Z PHONE v0.11.0.33: setup OK; boot died before launchd: "fatal: cache dir .../root/System/Cryptexes/OS/
  System/Library/Caches/com.apple.dyld: No such file or directory" (loader.cpp:820-822; shared_cache_dir kDirs[0]).
  System/Cryptexes/OS = 34-byte symlink (all-files.txt.gz). Fixed: keep the link (remote filter + last-step walk). Owner said Do.
  Also asked: boot straight into Safari, no Home Screen -> researching (UNVERIFIED whether a UIKit app runs without SpringBoard).
- 2026-12-20 DECISION FACT (from measure runs 50520448459 + 50526493622 already in this journal, no new run): a boot to
  Home Screen + Safari read 83 of 85 shared-cache files (6.25 GB unpacked on disk) and touched 1.99 GB of them in memory
  (+0.70 GB System volume). ikernel maps cache files from disk, so ANY "install whole files" build that boots SpringBoard
  + Safari needs >= ~6.3 GB on disk -> cannot fit a phone with 3 GB free. Only on-demand fetch (B: ikernel fetches cache
  pages from Apple's IPSW when first touched) can. App Lock on-device key: not yet found (binaries not on box; web: none).
- 2026-12-20 ~22:40Z OWNER: stop using the phone as the test bench. Phone v0.11.0.34 log 22:26Z: same "cache dir" fatal
  (setup did not re-run: Kernel.hasFirmware = root/sbin/launchd exists -> no reinstall; UNVERIFIED on phone).
  NEW: .github/workflows/minimal-boot.yml = same remote install (+ -remote-extra paths) + ikernel /sbin/launchd from
  ghcr.io/tiann/idroid:latest on the arm runner; prints the first error. Loop: dispatch with extra=..., read, add, repeat;
  phone only gets a build after the runner reaches SpringBoard/Safari.
- 2026-12-20 23:10 run 50679127544 FAILED at download step (reason unreadable: job log BlobNotFound after cancel); Collect-logs hung 2 h (adb logcat waits for absent device). Fix 42500dd: download status/size logging + timeout 60 on adb. New run watching (be4j02rhv).

## 2026-12-20 ~23:10 UTC — Cuttlefish run 50692507096 failed: image files 404
- VERIFIED (downloads.txt in artifact cf-50692507096): build 10449138 aosp_cf_arm64_phone img zip + cvd-host_package both HTTP 404 from storage.googleapis.com (files expired).
- VERIFIED (ci.android.com /builds/latest probe): aosp-main-throttled / aosp_cf_arm64_only_phone-trunk_staging-userdebug latest = 13282034. aosp_cf_arm64_phone on aosp-main still points at dead 10449138.
- Commit 721a995: workflow now uses 13282034 + arm64_only target, curl -f + pipefail. New run started by push.
- NEXT: read the new run's downloads/boot/launch results.
- 2026-12-21 VERIFIED minimal-boot runs 50689203109 (12 rounds) + 50690859319 (40 rounds), owner's add-only-what-the-error-names
  loop on the arm runner: EVERY round died in launchd (pid 1) with a fault inside a not-kept subcache; 51 subcaches added one by
  one (.01 .03 .05 .11 .21 .24 ... .52), root grew 9.4 MB -> 4.3 GB and launchd still never got past its own start. Later faults
  sit at subcache starts (0x1a0400000, 0x218400000, 0x220400000, ...): something in launchd's startup touches each subcache in turn.
  Conclusion from this loop (not from measurements): keeping whole subcache files cannot fit 3 GB; only page-level fetch can.
  NEXT: owner decision (no more phone builds from this path).

## 2026-12-20 ~23:30 UTC — Cuttlefish run 50693274357 failed: build 13282034 files also deleted
- VERIFIED: img zip 404; Playwright render of build page: "archived and some of its artifacts have been deleted"; android-info.txt and cvd-host_package both NoSuchKey.
- VERIFIED: aosp-main-throttled grid newest build 13282034 = 2025-03-27; public AOSP CI publishes nothing newer.
- RESULT: the Cuttlefish-on-GitHub route has no image to boot. Route BLOCKED as of 2026-12-20 (needs another ARM64 image source or an AOSP build).
- NEXT: report to user; await direction.

### 2026-12-21 owner clarification (Safari engine / two WebKits)
- "Safari's engine" in the stub idea = Safari's engine FROM iDROID: Apple's iOS Safari binaries as ikernel runs them (24B156), incl. the WebKit inside the real Safari engine (Apple's iOS build in the shared cache). NOT the developer WebKit (open-source webkit.org / WPE / WebKitGTK). Rule refined in ~/.claude/rules/webkit-is-not-ios-safari.md; plan doc section updated. Idea still rests on the lazy cache (slice 3) first.
