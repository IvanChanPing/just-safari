#!/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
# Just Safari's APK: iDroid's official release APK (OFFICIAL, the same version as this source) with
# the parts this fork changes built from this source and put in its place:
#   - the app's code (app/src: classes.dex), its manifest and resources (new name, icon and boot
#     picture; app id com.ivanchanping.justsafari via aapt2 --rename-manifest-package, which keeps
#     relative class names on the original dev.idroid.panel: AOSP tools/aapt2/link/ManifestFixer.cpp)
#   - fwprep (lib/arm64-v8a/libfwprep.so), which now trims iOS's launchd jobs to what Safari uses
#     (tools/fwprep/justsafari.go)
#   - ikernel (lib/arm64-v8a/libikernel.so), including the software surface allocator
# Every other file (the GPU host and drivers, the guest daemons and bundles, notices) is
# the official APK's, unchanged: this fork changes none of their sources.
#   OFFICIAL=iDroid-v0.11.0.apk VERSION_NAME=0.11.0.1 VERSION_CODE=n KS=.. KS_PASS=.. scripts/build-just-safari.sh
set -eu
cd "$(dirname "$0")/.."
PKG=com.ivanchanping.justsafari
SDK="$ANDROID_HOME"
BT="$SDK/build-tools/$(ls "$SDK/build-tools" | sort -V | tail -1)"
JAR="$SDK/platforms/android-37.0/android.jar"
O=build/js
rm -rf "$O" && mkdir -p "$O/classes" "$O/hidden-classes" "$O/dex" "$O/gen"
"$BT/aapt2" compile --dir app/res -o "$O/res.zip"
"$BT/aapt2" link --debug-mode -o "$O/base.apk" -I "$JAR" --manifest app/AndroidManifest.xml --java "$O/gen" \
  --custom-package dev.idroid.panel --rename-manifest-package "$PKG" \
  --version-code "$VERSION_CODE" --version-name "$VERSION_NAME" "$O/res.zip"
javac --release 8 -Xlint:-options -cp "$JAR" -d "$O/hidden-classes" $(find app/hidden-api -name '*.java')
CP="$JAR:$O/hidden-classes"; RUNTIME_JARS="$(ls app/libs/runtime/*.jar 2>/dev/null || true)"
for rj in $RUNTIME_JARS; do CP="$CP:$rj"; done
javac --release 8 -Xlint:-options -cp "$CP" -d "$O/classes" $(find app/src "$O/gen" -name '*.java')
find "$O/classes" -name '*.class' > "$O/dex-args.txt"
for rj in $RUNTIME_JARS; do printf '%s\n' "$rj" >> "$O/dex-args.txt"; done
"$BT/d8" --lib "$JAR" --min-api 26 --output "$O/dex" "@$O/dex-args.txt"
if "$BT/dexdump" "$O/dex/classes.dex" | grep -qE "Class descriptor.*Landroid/(net/wifi/IWifiManager|bluetooth/IBluetoothManager|app/IActivityManager)"; then
  echo "build-just-safari.sh: compile-only hidden-api stub leaked into classes.dex" >&2; exit 1
fi
scripts/build-fwprep.sh android
# The selective installer invokes the APK's packer and verifies every frame.
SAFARI_SEEKABLE=ON scripts/build.sh
"$ANDROID_NDK/toolchains/llvm/prebuilt/linux-x86_64/bin/llvm-strip" build/android/ikernel build/android/safari-pack
# Package the same kernel sources exercised by the ARM64 workflow.
python3 - "$OFFICIAL" "$O/base.apk" "$O/dex" build/android/fwprep build/android/ikernel "$O/unsigned.apk" <<'PY'
import sys, zipfile, os
official, base, dexdir, fwprep, ikernel, out = sys.argv[1:]
ours = lambda n: n in ("AndroidManifest.xml", "resources.arsc") or n.startswith("res/")
replaced = lambda n: ours(n) or (n.startswith("classes") and n.endswith(".dex")) or n.startswith("META-INF/") or n in ("lib/arm64-v8a/libfwprep.so", "lib/arm64-v8a/libikernel.so")
with zipfile.ZipFile(official) as zo, zipfile.ZipFile(base) as zb, zipfile.ZipFile(out, "w") as zw:
    kept = 0
    for i in zo.infolist():
        if replaced(i.filename): continue
        zw.writestr(i, zo.read(i)); kept += 1
    for i in zb.infolist():
        if ours(i.filename): zw.writestr(i, zb.read(i))
    for d in sorted(os.listdir(dexdir)):
        zw.write(os.path.join(dexdir, d), d, zipfile.ZIP_DEFLATED)
    zw.write(fwprep, "lib/arm64-v8a/libfwprep.so", zipfile.ZIP_DEFLATED)
    zw.write(ikernel, "lib/arm64-v8a/libikernel.so", zipfile.ZIP_DEFLATED)
    zw.write("build/android/safari-pack", "lib/arm64-v8a/libsafaripack.so", zipfile.ZIP_DEFLATED)
    zw.write("build/android/zstd-LICENSE.txt", "assets/zstd-LICENSE.txt", zipfile.ZIP_DEFLATED)
    print("official entries kept:", kept, "| from this source: manifest, resources,", ", ".join(sorted(os.listdir(dexdir))), "+ libfwprep.so and libikernel.so")
PY
"$BT/zipalign" -f 4 "$O/unsigned.apk" "$O/aligned.apk"
"$BT/apksigner" sign --ks "$KS" --ks-pass "pass:$KS_PASS" --key-pass "pass:$KS_PASS" --out "$O/just-safari.apk" "$O/aligned.apk"
# Read back what was made: signer, package, name, launcher class.
"$BT/apksigner" verify --print-certs "$O/just-safari.apk" | grep -m2 'SHA-256\|DN'
"$BT/aapt2" dump badging "$O/just-safari.apk" > "$O/badging.txt"
grep -E "^package:|^application-label:|^launchable-activity" "$O/badging.txt"
grep -q "^package: name='$PKG'" "$O/badging.txt" || { echo "wrong package" >&2; exit 1; }
grep -q "launchable-activity: name='dev.idroid.panel.MainActivity'" "$O/badging.txt" || { echo "launcher class is not dev.idroid.panel.MainActivity" >&2; exit 1; }
unzip -l "$O/just-safari.apk" | grep -c 'lib/arm64-v8a/' | sed 's/^/native libraries: /'
ls -l "$O/just-safari.apk"
