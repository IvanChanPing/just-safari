# Just Safari — task journal

## CURRENT STATE / NEXT STEP
- Goal (owner 2026-12-19): installable app = iDroid booting iOS with only what Safari needs; own public repo.
- DONE: repo IvanChanPing/just-safari (PUBLIC) = iDroid v0.11.0 + 7f8c4b1 (fwprep trim justsafari.go + keep list,
  rename to "Just Safari"/com.ivanchanping.justsafari, compass icon + boot picture, CI build.yml + idroid-safari.yml).
  Secrets JUSTSAFARI_KEYSTORE/KS_PASS set; key /root/.config/keystores/just-safari.keystore (SHA-256 DC:9C:84:50:...:F0:E8).
  Old branch idroid-just-safari deleted from iosmaps-rea-macos (moved here).
- IN PROGRESS: first Build run 50513956535 (watcher in background).
- NEXT: read run result; if green, give owner the release link (just-safari.apk). If red, read log, 3-search, fix.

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
