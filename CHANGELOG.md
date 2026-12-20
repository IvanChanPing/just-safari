# Changelog — Just Safari

## 2026-12-20 11:48 UTC — selective setup v2
- Stage only MobileSafari from removable apps during selective setup. Require that exact list in ARM64 CI.

## 2026-12-20 11:46 UTC — selective setup v1
- Use the phone profile from run 50617894993 in fwprep and ARM64 CI. Bundle path hashes only.
- Add an explicit Android setup choice for selected Apple ranges with a 3.90 GB per-attempt limit,
  saved ranges, progress and cancellation. The first selective run (50619515767) used 3,896,979,774 bytes.
  Keep bulk downloading disabled and retain local file support.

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
