# Changelog — Just Safari

## 2026-12-19 — first version (on iDroid v0.11.0)
- Forked iDroid v0.11.0 (tiann/iDroid 4dd8a9a) unchanged as the first commit.
- fwprep: just-Safari trim (`justsafari.go`) after iDroid's own prune: launchd jobs / app extensions not in
  `justsafari_keep.go` (the processes real iOS Safari used to load apple.com, CI runs 50418455482 + 50423605021 in
  IvanChanPing/iosmaps-rea-macos) are removed; core labels and dev.idroid.* jobs stay; prune stamp p1-2-v34-justsafari1
  so existing roots re-prune. Report written to System/Library/xpc/.launchd.justsafari. Unit test justsafari_test.go.
- App: name "Just Safari", app id com.ivanchanping.justsafari (aapt2 --rename-manifest-package; Java classes stay
  dev.idroid.panel), provider authorities renamed, update check reads this repo's releases, compass icon and boot picture.
- CI: build.yml (fwprep vet+test, then the APK from the official v0.11.0 APK + rebuilt parts, signed with the fixed key
  SHA-256 DC:9C:84:50:...:F0:E8, one release per build); idroid-safari.yml (moved from iosmaps-rea-macos branch idroid-just-safari).
- Fix (CI run 50513956535): keep list moved from an embedded .txt into justsafari_keep.go; with-apfs.sh builds from a copy holding only *.go, so go:embed found no file.

## 2026-12-19 — download-size research and measurement
- docs/lazy-download-research.md: how others solve "use only part of a huge image" (SOCI, eStargz, IncFS, debloating
  paper), research method, answers from fwprep/ikernel/AOSP source, planning method, open questions. Owner target: first
  download under 1 GB, as small as possible.
- tools/fwprep/download_measure_test.go + idroid-safari.yml measure step: after a measure session, which pages of each
  file iOS loaded (mincore), then exactly those bytes fetched again from Apple's IPSW by HTTP range through fwprep's own
  zip/AEA/APFS readers -> out/download.txt (bytes a fetch-on-first-use download would need) and out/download-ranges.txt.

## 2026-12-20 — setup without the 10.8 GB download (owner: new phone has 3 GB free)
- fwprep `install -remote-ipsw URL` (tools/fwprep/remoteipsw.go): reads Apple's IPSW in place by HTTP Range and fetches
  only the files the root keeps: Safari.app, usr/lib/dyld, sbin/launchd, main dyld_shared_cache_arm64e. App cryptex,
  registry, Data-volume files and the disk (newfs_apfs needs the subcaches) are skipped: the last step deleted them anyway.
  Code patches still applied to the main cache file; Safari staged into a bundle container as before. stderr reports
  requests/bytes fetched.
- App: DownloadService no longer downloads; FirmwareInstall passes -remote-ipsw device.ipswUrl; free-space check 512 MB
  (Setup.JUST_SAFARI_STORAGE); welcome/firmware text say only Safari's files are downloaded.
- CI build.yml: fwprep job runs the remote install against the real IPSW and checks the four kept files and Safari's staging.
- Expected on the phone: setup finishes; iOS stops when launchd starts (its libraries are in the subcaches not kept); the
  app uploads ikernel.log. No disk image now (was made by newfs_apfs).

## 2026-12-20 — keep the System/Cryptexes/OS link
- Phone log (v0.11.0.33, OnePlus CPH2583): boot stopped before launchd with "fatal: cache dir .../root/System/Cryptexes/OS/
  System/Library/Caches/com.apple.dyld: No such file or directory" (kernel/loader.cpp map_shared_cache). That path is a
  34-byte link in the System volume; the remote install did not fetch it and install's last step deleted links.
- Fix: remoteSystemKeep and the last-step keep list include System/Cryptexes/OS; CI checks the link reaches the cache.

## 2026-12-22 — phone install (branch lazy-cache, not in an APK yet)
- fwprep `install -remote-ipsw URL -phone`: the system Safari needs in about 2.5 GB, read in place from Apple's IPSW; the rest are placeholders ikernel
  fetches from `fwprep cachefill` when iOS opens or runs them. 14 daemons Safari does without are no longer started.
- lazy-boot.yml: lazy=install boots that install from an f2fs disk.
- Phone install: neighbouring cache pieces merged; other apps' files stay empty; four large files (emoji font, symbols, ICU data) fetched in parts.
- ikernel: thread_suspend waits 10 s; crash messages no longer fetch the whole cache.
- App: filler process beside iOS, setup passes -phone and asks for 2.9 GB, splash ends when Safari runs, our ikernel in the APK (CI artifact only).

## 2026-12-22 — the parts iOS reads come during setup; the app is tested on an Android emulator
- tools/fwprep/phone/holes.txt: the 487 parts of the emoji font, the symbol files and ICU's data that 5 of 5 installs read (run 50988319082).
- lazy-boot.yml job `app` + tools/app-emulator-test.py + scripts/stand-in-ikernel.sh: setup tapped through on an x86_64 emulator with the real
  download, the filler, its restart, the log upload, a second start. iOS itself is a stand-in there.
- App: "Starting iOS for the first time" only the first time (Filler.STARTED); the setup page says about 3.6 GB is downloaded.
- build.yml: ninja for our ikernel, which main's release builds from now on.
