# SPDX-License-Identifier: GPL-3.0-or-later
"""Launch through Android Home and drive the signed app using visible controls."""
import os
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


def screen(label, required, forbidden=(), launcher=False, ready=None, scroll=False):
    """Require two matching views, saving the actual screen and hierarchy."""
    deadline = time.monotonic() + WINDOW
    previous = None
    last_view = None
    while time.monotonic() < deadline:
        dump = adb("shell", "uiautomator", "dump", "/sdcard/welcome.xml")
        if b"dumped" not in dump.lower():
            continue
        xml = adb("exec-out", "cat", "/sdcard/welcome.xml")
        (OUT / (label + ".xml")).write_bytes(xml)
        nodes = [n for n in ET.fromstring(xml).iter("node")
                 if launcher or n.get("package") == PACKAGE]
        words = [n.get("text", "") + " " + n.get("content-desc", "") for n in nodes]
        visible = " ".join(words)
        # A long GPU refusal can push the CPU link beyond the viewport.
        # Swipe inside the report, never the navigation bar. Stop at unchanged content.
        if scroll and words == previous and ready and not ready(nodes):
            area = next((n for n in nodes if n.get("scrollable") == "true"), None)
            if area is not None:
                # UI Automator reports the entire TextView at every offset.
                # Compare rendered frames, then fling through the remaining report.
                frame = adb("exec-out", "screencap", "-p")
                if frame == last_view:
                    continue
                last_view = frame
                l, t, r, b = map(int, re.findall(r"\d+", area.get("bounds")))
                x = str((l + r) // 2)
                adb("shell", "input", "swipe", x, str(b - (b-t)//8), x, str(t + (b-t)//8), "110")
                previous = None
                continue
        if (all(s.casefold() in visible.casefold() for s in required) and words and words == previous
                and (ready is None or ready(nodes))):
            (OUT / (label + ".png")).write_bytes(adb("exec-out", "screencap", "-p"))
            if any(s in visible for s in forbidden):
                raise RuntimeError(visible)
            return nodes
        previous = words
    raise TimeoutError(label)


def tap(nodes, text):
    """Press the visible button in the focused guide and retain the input evidence."""
    node, = [n for n in nodes if text.casefold() in
             (n.get("text", "").casefold(), n.get("content-desc", "").casefold())
             and n.get("enabled") == "true" and n.get("clickable") == "true"]
    x, y, right, bottom = map(int, re.findall(r"\d+", node.get("bounds")))
    center = str((x + right) // 2), str((y + bottom) // 2)
    window = adb("shell", "dumpsys", "window", "windows").decode(errors="replace")
    focus = [line for line in window.splitlines() if "mCurrentFocus" in line]
    print(text, center, focus, flush=True)
    if focus and not any(node.get("package") in line for line in focus):
        raise RuntimeError("another window has focus")
    # Android 11's input tap gives DOWN and UP the same timestamp. Use a
    # stationary touch held just beyond ViewConfiguration's 100 ms tap timeout.
    result = adb("shell", "input", "touchscreen", "swipe", *center, *center, "120")
    print(result.decode(errors="replace"), flush=True)


def launch():
    """Find the actual icon on Home or in All Apps. Never start an activity directly."""
    adb("shell", "input", "keyevent", "KEYCODE_HOME")
    home = screen("home", [], launcher=True)
    if any(n.get("text") == "Just Safari" for n in home):
        tap(home, "Just Safari")
        return
    width, height = map(int, re.findall(rb"(\d+)x(\d+)", adb("shell", "wm", "size"))[-1])
    x = str(width // 2)
    # A cold Pixel launcher may still be on Home after the first gesture.
    # Repeat only while the launcher shows the same Home controls.
    deadline = time.monotonic() + WINDOW
    while time.monotonic() < deadline:
        adb("shell", "input", "swipe", x, str(height * 4 // 5), x, str(height // 6), "300")
        apps = screen("apps", [], launcher=True)
        if any("Just Safari" in (n.get("text"), n.get("content-desc")) for n in apps):
            tap(apps, "Just Safari")
            return
        if not any(n.get("text") == "Messages" and n.get("package") == "com.google.android.apps.nexuslauncher"
                   for n in apps):
            break
    raise TimeoutError("Just Safari icon missing from launcher")


def enabled(nodes, text):
    return any(n.get("text", "").casefold() == text.casefold() and n.get("enabled") == "true" for n in nodes)


def stream():
    """Confirm the real transfer. Never capture the private input field after typing."""
    tap(screen("firmware", ["Stream Safari"]), "Stream Safari · 3.50 GB")
    dialog = screen("confirm", ["Use Wi-Fi."])
    field, = [n for n in dialog if n.get("class") == "android.widget.EditText"]
    left, top, right, bottom = map(int, re.findall(r"\d+", field.get("bounds")))
    adb("shell", "input", "tap", str((left + right) // 2), str((top + bottom) // 2))
    code_path = Path(os.environ["RUNNER_TEMP"]) / "setup-code"
    if not code_path.exists():
        print("Launcher through private input prompt only", flush=True)
        return
    code = code_path.read_text().strip()
    if not re.fullmatch("[A-Za-z0-9_-]{22}", code):
        raise ValueError("Invalid private input")
    # Use stdin so subprocess errors cannot echo the code in their command line.
    subprocess.run(["adb", "shell"], input=f"input text '{code}'\n".encode(), check=True)
    adb("shell", "input", "keyevent", "KEYCODE_ENTER")
    # A single-line password field accepts Done. Re-read the current button bounds.
    adb("shell", "uiautomator", "dump", "/sdcard/welcome.xml")
    nodes = list(ET.fromstring(adb("exec-out", "cat", "/sdcard/welcome.xml")).iter("node"))
    tap(nodes, "Download Safari files")
    deadline = time.monotonic() + 1800  # Bound the multi-GB transfer on hosted runners.
    while time.monotonic() < deadline:
        adb("shell", "uiautomator", "dump", "/sdcard/welcome.xml")
        xml = adb("exec-out", "cat", "/sdcard/welcome.xml")
        if b'password="true"' in xml:
            continue
        (OUT / "transfer.xml").write_bytes(xml)
        nodes = list(ET.fromstring(xml).iter("node"))
        if b"Preparing failed" in xml or b"Resume Safari" in xml:
            raise RuntimeError("Installer stopped. See transfer.xml and last.png")
        if b"The firmware is installed." in xml and enabled(nodes, "Next"):
            tap(nodes, "Next")
            tap(screen("first-boot", ["Start iOS"]), "Start iOS")
            # Guest UI is a rendered surface. Retain frames for visual inspection.
            for i in range(12):
                (OUT / f"boot-{i}.png").write_bytes(adb("exec-out", "screencap", "-p"))
                adb("shell", "uiautomator", "dump", "/sdcard/welcome.xml")
            return
    raise TimeoutError("Installation did not complete")


try:
    adb("install", "just-safari.apk")
    launch()
    expected = ["Safari · iOS", "3.90 GB", "9 GB free", "Set up Safari"]
    old = ["10.8 GB", "10.5 GB", "13.7 GB", "5.0 GB"]
    tap(screen("welcome", expected, old + ["iPadOS"]), "Set up Safari")
    tap(screen("checks", ["This device", "Processor"]), "Back")
    tap(screen("returned", expected, old + ["iPadOS"]), "Other systems")
    tap(screen("expanded", expected + ["iPadOS", "Local IPSW required"], old), "Hide other systems")
    tap(screen("collapsed", expected, old + ["iPadOS"]), "Set up Safari")
    tap(screen("device", ["This device", "Processor"]), "Next")
    graphics = screen("graphics", ["Graphics"], scroll=True, ready=lambda ns:
                      enabled(ns, "Next") or enabled(ns, "Use CPU rendering anyway"))
    if not enabled(graphics, "Next"):
        tap(graphics, "Use CPU rendering anyway")
        tap(screen("cpu", ["Use anyway"], ready=lambda ns: enabled(ns, "Use anyway")), "Use anyway")
        graphics = screen("renderer", ["Graphics"], ready=lambda ns: enabled(ns, "Next"))
    tap(graphics, "Next")
    tap(screen("background", ["Running in the background"]), "Next")
    stream()
finally:
    (OUT / "last.png").write_bytes(adb("exec-out", "screencap", "-p"))
    (OUT / "crash.txt").write_bytes(adb("logcat", "-b", "crash", "-d"))
    (OUT / "input.txt").write_bytes(adb("shell", "dumpsys", "input"))
