# Just Safari — task journal

## CURRENT STATE / NEXT STEP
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
