#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# SCRIPTLOOKUP_OK: adb shell uiautomator dump / input tap / screencap, as in the emulator scripts used in our other repos
"""The app itself on an Android emulator (lazy-boot.yml, job app): taps through the whole setup as a user does, with the real
download from Apple, then starts "iOS" (scripts/stand-in-ikernel.sh, the emulator cannot run iOS) and looks at what the app did.
Usage: app-emulator-test.py APK OUTDIR. Exit 1 if a check fails; OUTDIR has a screenshot per step, the logs and checks.txt."""
import re
import subprocess
import sys
import time
import xml.etree.ElementTree as ET

APK, OUT = sys.argv[1], sys.argv[2]
PKG = "com.ivanchanping.justsafari"
FILES = f"/data/data/{PKG}/files"
MARK = f"{FILES}/root/System/Library/Caches/idroid/phone-install"
checks, shots = [], [0]


def adb(*a, timeout=120):
    return subprocess.run(["adb", *a], capture_output=True, timeout=timeout)


def sh(cmd, timeout=300):
    return adb("shell", cmd, timeout=timeout).stdout.decode(errors="replace").strip()


def say(s):
    print(f"{time.strftime('%H:%M:%S')} {s}", flush=True)


def check(name, ok, detail=""):
    checks.append((name, bool(ok), detail))
    say(f"{'PASS' if ok else 'FAIL'} {name} {detail}")


def shot(name):
    shots[0] += 1
    with open(f"{OUT}/{shots[0]:02d}-{name}.png", "wb") as f:
        f.write(adb("exec-out", "screencap", "-p").stdout)


def nodes():
    """[(text, enabled, x, y)] of the screen, [] while it does not hold still."""
    r = sh("rm -f /sdcard/ui.xml; uiautomator dump /sdcard/ui.xml >/dev/null 2>&1; cat /sdcard/ui.xml")
    try:
        tree = ET.fromstring(r[r.index("<?xml"):])
    except (ValueError, ET.ParseError):
        return []
    out = []
    for n in tree.iter("node"):
        t = n.get("text") or n.get("content-desc") or ""
        b = [int(v) for v in re.findall(r"\d+", n.get("bounds", ""))]
        if t and len(b) == 4 and b[3] > b[1]:
            out.append((t, n.get("enabled") == "true", (b[0] + b[2]) // 2, (b[1] + b[3]) // 2))
    return out


def tap(texts, seconds=60, scroll=False):
    """Taps the first of these buttons that is there and enabled; answers which. An update offer (Later) or Android's full
    screen hint (Got it) over the page is put away first."""
    end = time.time() + seconds
    while time.time() < end:
        seen = nodes()
        for want in ["Later", "Got it", *texts]:
            hit = [n for n in seen if n[0].strip().lower() == want.lower() and n[1]]
            if hit:
                sh(f"input tap {hit[0][2]} {hit[0][3]}")
                say(f"tapped {want!r}")
                time.sleep(1)
                if want in texts:
                    return want
                break
        else:
            if scroll and seen:
                sh("input swipe 540 1700 540 700 300")
            time.sleep(1)
    say(f"none of {texts} in {seconds} s; on screen: {[n[0][:60] for n in nodes()]}")
    return None


def until(what, cmd, seconds):
    t0 = time.time()
    while time.time() - t0 < seconds:
        if sh(cmd):
            return check(what, True, f"after {time.time() - t0:.0f} s")
        time.sleep(3)
    check(what, False, f"not in {seconds} s")


def setup():
    check("Start on the welcome page", tap(["Start"], 120))
    shot("device")
    say(f"device page: {[n[0][:80] for n in nodes()]}")
    ok = tap(["Next"], 30)
    check("device page lets the setup go on", ok)
    if not ok:
        return False
    time.sleep(20)  # the GPU's answer
    shot("gpu")
    # The emulator's GPU cannot draw for iOS: the guide's own way past that.
    if tap(["Next"], 10) is None:
        tap(["Use CPU rendering anyway"], 60, scroll=True)
        shot("gpu-cpu")
        tap(["Use anyway"], 40)
        check("GPU page lets the setup go on with the CPU", tap(["Next"], 60))
    shot("background")
    check("background page lets the setup go on", tap(["Next"], 30))
    shot("firmware")
    ok = tap(["Download"], 60, scroll=True)
    check("Download button", ok)
    if not ok:
        return False
    tap(["Allow"], 10)  # notifications
    t0 = last = time.time()
    while time.time() - t0 < 1500 and not sh(f"ls {MARK} 2>/dev/null"):
        if time.time() - last > 45:
            last = time.time()
            shot("installing")
            say(f"{last - t0:.0f} s: " + sh(f"tail -c 200 {FILES}/fwprep.log; du -sm {FILES}/root.new | cut -f1").replace("\n", " | "))
            if not sh("pidof libfwprep.so"):
                break
        time.sleep(5)
    ok = sh(f"ls {MARK} 2>/dev/null")
    time.sleep(3)
    shot("installed")
    check("setup's download and install end", ok, f"{time.time() - t0:.0f} s; " + sh(f"tail -n 2 {FILES}/fwprep.log").replace("\n", " | "))
    return ok


def start(before):
    used = int(sh("df -k /data | tail -n 1").split()[2]) - before
    say(f"/data grew by {used / 1024:.0f} MiB; files: " + sh(f"find {FILES}/root -type f | wc -l"))
    icu = f"{FILES}/root/usr/share/icu/icudt78l.dat"
    say("holed file: " + sh(f"getfattr -d {icu} 2>&1 | tr -d '\\0' | head -c 300; stat -c '%s bytes, %b blocks' {icu}"))
    check("Next after the install", tap(["Next"], 40))
    shot("first-start")
    check("Start iOS", tap(["Start iOS"], 40))
    until("filler process", "pgrep -f '[c]achefill'", 60)
    until("the stand-in was started and asked the filler", f"grep 'MobileSafari now' {FILES}/ikernel.log", 240)
    asked = re.findall(r"asked '(.*)': (\d+) bytes", sh(f"cat {FILES}/ikernel.log"))
    for q, n in asked:
        check(f"filler answers '{q}'", int(n) > (508608 if q.startswith("file") else 131072), f"{n} bytes")
    check("three questions asked", len(asked) == 3)
    until("home-ready written", f"ls {FILES}/root/private/var/idroid/home-ready 2>/dev/null", 60)
    time.sleep(5)
    shot("running")
    for _ in range(3):  # permissions Android asks about
        if tap(["While using the app", "Allow"], 8) is None:
            break
    shot("running-2")
    old = sh("pgrep -f '[c]achefill'")
    sh(f"kill {old}")
    time.sleep(6)
    new = sh("pgrep -f '[c]achefill'")
    check("a filler that ends is started again", new and new != old, f"{old} -> {new}")
    until("logs reach the server", "logcat -d -s iDroid:I | grep 'log sent to just-safari-filler: HTTP 200'", 120)
    check("Safari's first start is remembered", sh(f"ls {FILES}/root/private/var/idroid/safari-started 2>/dev/null"))
    sh(f"am force-stop {PKG}")
    time.sleep(3)
    sh(f"rm {FILES}/ikernel.log")  # or the first start's answers count for the second
    sh(f"am start -n {PKG}/dev.idroid.panel.MainActivity")
    time.sleep(10)
    until("second start goes straight to iOS", f"pgrep -f '[c]achefill' >/dev/null && grep 'MobileSafari now' {FILES}/ikernel.log", 240)
    shot("second-start")


def main():
    adb("root")
    time.sleep(3)
    adb("wait-for-device")
    r = adb("install", "-r", APK, timeout=600)
    check("APK installs", b"Success" in r.stdout, (r.stdout + r.stderr).decode(errors="replace").strip()[-200:])
    sh("settings put global settings_enable_monitor_phantom_procs false")  # what the guide asks of the user
    sh("logcat -G 16M; logcat -c")
    say(sh("getprop ro.product.cpu.abilist; uname -r; df -h /data; mount | grep ' /data '"))
    # An arm64 app on the x86_64 emulator reads /system/etc/cpuinfo.arm64.txt as /proc/cpuinfo (ART native_bridge.cc MountCpuinfo).
    # It has no "atomics", so the guide rightly refuses the processor; the test says it has, to see the pages after that one.
    cpu, own = "/system/etc/cpuinfo.arm64.txt", "/data/local/tmp/cpuinfo.txt"
    say("cpuinfo: " + sh(f"ls -lZ {cpu} /system/lib64/arm64/cpuinfo 2>&1; grep -m1 Features {cpu}"))
    sh(f"sed 's/^Features.*/& atomics/' {cpu} > {own}; chmod 644 {own}; chcon u:object_r:system_file:s0 {own}; mount --bind {own} {cpu}")
    check("the emulator's cpuinfo has atomics", "atomics" in sh(f"grep -m1 Features {cpu}"))
    # Just booted, Android is busy for minutes (run 51000435003: load 20.8, "Process system isn't responding" over the app).
    # Its error dialogs are hidden as well; a freeze of this app is looked for in the log instead (below).
    sh("settings put global hide_error_dialogs 1")
    t0 = time.time()
    while float(sh("cat /proc/loadavg").split()[0]) > 3 and time.time() - t0 < 300:
        time.sleep(5)
    say(f"settled after {time.time() - t0:.0f} s, load {sh('cat /proc/loadavg')}")
    before = int(sh("df -k /data | tail -n 1").split()[2])
    sh(f"am start -n {PKG}/dev.idroid.panel.MainActivity")
    time.sleep(8)
    shot("welcome")
    try:
        if setup():
            start(before)
    except Exception as e:  # the logs below are wanted most then
        check("the test itself", False, repr(e))
    crashes = sh(f"logcat -d -b crash | grep -A25 '{PKG}'")
    check("no crash of the app", not crashes, crashes[:1500])
    frozen = sh(f"logcat -d | grep 'ANR in {PKG}'")
    check("no freeze of the app", not frozen, frozen[:500])
    for name in ("fwprep.log", "filler.log", "ikernel.log", "gpu-probe.log", "gpu-host.log"):
        with open(f"{OUT}/{name}", "w") as f:
            f.write(sh(f"cat {FILES}/{name} 2>/dev/null"))
    with open(f"{OUT}/logcat.txt", "w") as f:
        f.write(sh("logcat -d"))
    with open(f"{OUT}/checks.txt", "w") as f:
        f.writelines(f"{'PASS' if ok else 'FAIL'} {n} {d}\n" for n, ok, d in checks)
    bad = [n for n, ok, _ in checks if not ok]
    say(f"{len(checks) - len(bad)} of {len(checks)} checks pass; failed: {bad}")
    return 1 if bad else 0


sys.exit(main())
