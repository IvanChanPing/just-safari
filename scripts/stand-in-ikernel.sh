#!/system/bin/sh
# SPDX-License-Identifier: GPL-3.0-or-later
# In place of ikernel in the emulator test's APK (tools/app-emulator-test.py), never in a release: the x86_64 emulator cannot run
# iOS. It does the two things the app sees of ikernel: "formats" the disk during setup (fwprep makeDisk looks for NXSB) and,
# at a boot, asks the filler for a file, a part and a cache piece as ikernel does, then is a process called MobileSafari.
# SCRIPTLOOKUP_OK: toybox netcat -U and -W read in landley/toybox toys/net/netcat.c
case " $* " in
  *newfs_apfs*) printf NXSB | dd of=disks/disk0s1 bs=1 seek=32 conv=notrunc; exit ;;
esac
echo "stand-in ikernel: $*"
cd root/private/preboot/Cryptexes/OS/System/Library/Caches/com.apple.dyld || exit 1
n=0
while [ ! -S lazyfill.sock ] && [ $n -lt 60 ]; do sleep 1; n=$((n+1)); done
echo "filler's socket after $n s"
ask() { echo "asked '$*': $( { echo "$*"; sleep 20; } | toybox nc -U -W 15 lazyfill.sock | wc -c ) bytes"; }
ask file s 1152921500312071784
ask part s 1152921500312072752 1310720 131072
ask fill dyld_shared_cache_arm64e.25.dylddata 0 131072
echo "stand-in is MobileSafari now"
echo MobileSafari > /proc/self/comm
while :; do sleep 5; done
