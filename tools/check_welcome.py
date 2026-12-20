# SPDX-License-Identifier: GPL-3.0-or-later
"""Tap through the signed Android welcome screen without fetching firmware."""
import re
import subprocess
import time
import xml.etree.ElementTree as ET
from pathlib import Path

OUT = Path("welcome-ui")
OUT.mkdir(exist_ok=True)
PACKAGE = "com.ivanchanping.justsafari"
WINDOW = 45  # Allow emulator cold start and UI Automator idle detection.


def adb(*args):
    return subprocess.check_output(["adb", *args], timeout=60)


def screen(label, required, forbidden=()):
    """Require two matching views, saving the actual screen and hierarchy."""
    deadline = time.monotonic() + WINDOW
    previous = None
    while time.monotonic() < deadline:
        dump = adb("shell", "uiautomator", "dump", "/sdcard/welcome.xml")
        if b"dumped" not in dump.lower():
            continue
        xml = adb("exec-out", "cat", "/sdcard/welcome.xml")
        (OUT / (label + ".xml")).write_bytes(xml)
        nodes = [n for n in ET.fromstring(xml).iter("node") if n.get("package") == PACKAGE]
        words = [n.get("text", "") + " " + n.get("content-desc", "") for n in nodes]
        visible = " ".join(words)
        if all(s in visible for s in required) and words == previous:
            (OUT / (label + ".png")).write_bytes(adb("exec-out", "screencap", "-p"))
            if any(s in visible for s in forbidden):
                raise RuntimeError(visible)
            return nodes
        previous = words
    raise TimeoutError(label)


def tap(nodes, text):
    """Press the visible button in the focused guide and retain the input evidence."""
    node, = [n for n in nodes if n.get("text", "").casefold() == text.casefold()
             and n.get("enabled") == "true" and n.get("clickable") == "true"]
    x, y, right, bottom = map(int, re.findall(r"\d+", node.get("bounds")))
    center = str((x + right) // 2), str((y + bottom) // 2)
    window = adb("shell", "dumpsys", "window", "windows").decode(errors="replace")
    focus = [line for line in window.splitlines() if "mCurrentFocus" in line]
    print(text, center, focus, flush=True)
    if focus and not any(PACKAGE in line for line in focus):
        raise RuntimeError("another window has focus")
    # Android 11's input tap gives DOWN and UP the same timestamp. Use a
    # stationary touch held just beyond ViewConfiguration's 100 ms tap timeout.
    result = adb("shell", "input", "touchscreen", "swipe", *center, *center, "120")
    print(result.decode(errors="replace"), flush=True)


try:
    adb("install", "just-safari.apk")
    adb("shell", "am", "start", "-W", "-n", PACKAGE + "/dev.idroid.panel.MainActivity")
    expected = ["Safari · iOS", "3.90 GB", "9 GB free", "Set up Safari"]
    old = ["10.8 GB", "10.5 GB", "13.7 GB", "5.0 GB"]
    tap(screen("welcome", expected, old + ["iPadOS"]), "Set up Safari")
    tap(screen("checks", ["This device", "Processor"]), "Back")
    tap(screen("returned", expected, old + ["iPadOS"]), "Other systems")
    tap(screen("expanded", expected + ["iPadOS", "Local IPSW required"], old), "Hide other systems")
    screen("collapsed", expected, old + ["iPadOS"])
finally:
    (OUT / "last.png").write_bytes(adb("exec-out", "screencap", "-p"))
    (OUT / "crash.txt").write_bytes(adb("logcat", "-b", "crash", "-d"))
    (OUT / "input.txt").write_bytes(adb("shell", "dumpsys", "input"))
