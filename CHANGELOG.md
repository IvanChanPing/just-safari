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
