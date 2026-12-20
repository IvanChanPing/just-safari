# SPDX-License-Identifier: GPL-3.0-or-later
"""Gate iDroid panel actions on current frames, or inspect a retained frame offline."""

import io
import json
import os
import re
import subprocess
import sys
import time
from pathlib import Path

OUT = Path("out")
# The old capture reached Home in 85 s. Allow two full minutes for each live
# navigation, including the first launch, without relying on fixed delays.
WINDOW = 120
PANEL_TIMEOUT = 20  # Same bounded shot call as idroid-safari.yml.
# The positive control had consecutive 15 s bins with no new firmware reads.
# Require two such intervals, with the original 15 minute boot bound.
SAMPLE_SECONDS = 15
QUIET_SECONDS = 2 * SAMPLE_SECONDS
STARTUP_LIMIT = 900
PHRASES = {
    "home": ("settings", "search"),
    "safari": ("start page", "favorites", "privacy report"),
    "apple": ("apple.com", "iphone"),
    "tip": ("speed up your typing", "continue"),
    "keyboard": ("123", "qwe"),
    "wikipedia.org": ("wikipedia", "free encyclopedia"),
    "youtube.com": ("youtube", "shorts", "home"),
    "nytimes.com": ("new york", "top stories"),
    # 50577635903 shows the search homepage. The older account redirect is distinct.
    "google.com": ("google.com", "images", "all"),
}


def address_matches(path, domain):
    """Read the fixed panel's Safari toolbar independently of page text.

    Run 50636781202 shows footer text behind the domain. Separate the
    black address from the gray footer (luminance 79), then require an
    exact single-line match. Check against both that frame and 50632835338.
    """
    from PIL import Image

    with Image.open(path) as frame:
        if frame.size != (1170, 2532):
            return False
        bar = frame.crop((380, 2310, 790, 2410)).convert("L")
    data = io.BytesIO()
    bar.point(lambda level: 0 if level < 40 else 255).save(data, format="PNG")
    value = subprocess.check_output(
        ["tesseract", "stdin", "stdout", "-l", "eng", "--psm", "7"],
        input=data.getvalue(), timeout=PANEL_TIMEOUT,
    )
    return value.decode().strip().lower() == domain


def classify(path, stage):
    """Recognize the English benchmark screens. Blank or unfamiliar frames never count."""
    text = subprocess.check_output(
        ["tesseract", str(path), "stdout", "-l", "eng", "--psm", "11"],
        text=True, timeout=PANEL_TIMEOUT,
    )
    words = " ".join(text.lower().split())
    if "welcome to health" in words:
        return "health"
    # The country chooser in run 50627215378 obscured the page heading.
    # Treat it as a separate interaction, never as proof of navigation.
    if stage == "apple" and "choose another country or region" in words and "shop online" in words:
        return "country-chooser"
    if stage == "google.com" and "google account" in words and "email or phone" in words:
        return "account-redirect"
    # Keep every content check and the two-frame browser identity gate.
    # Supply the missing domain only when the toolbar itself reads exactly.
    if stage in PHRASES[stage] and stage not in words and address_matches(path, stage):
        words += " " + stage
    if all(term in words for term in PHRASES[stage]):
        if stage == "home":
            # Confirm the target itself even when no other removable apps exist.
            try:
                safari_icon(path)
            except ValueError:
                return "unconfirmed"
        return stage
    if stage == "keyboard" and all(term in words for term in PHRASES["tip"]):
        return "tip"
    return "unconfirmed"


def browser():
    """Identify a continuous browser lifetime by container PID and proc start ticks."""
    command = (
        'for f in /proc/[0-9]*/comm; do '
        'if read -r name < "$f" && [ "$name" = MobileSafari ]; then '
        'cut -d " " -f 1,22 "${f%/comm}/stat"; fi; done'
    )
    return subprocess.check_output(
        ["docker", "exec", "idroid", "sh", "-c", command],
        text=True, timeout=PANEL_TIMEOUT,
    ).strip()


def panel(*args):
    """Use the repository's panel client and fail on transport errors."""
    subprocess.run(
        ["python3", "js/tools/panel.py", *map(str, args)],
        timeout=PANEL_TIMEOUT, check=True,
    )


def log(label, observed, pid):
    """Keep ordered decisions without logging typed text or screenshot contents."""
    row = [time.monotonic_ns(), label, observed, pid]
    with (OUT / "checks.jsonl").open("a") as stream:
        print(json.dumps(row), file=stream)


def confirm(stage, label, owner=None, allow_tip=False, allow_country=False):
    """Two fresh matching observations before acting. Stop sending input on uncertainty."""
    deadline = time.monotonic() + WINDOW
    previous = None
    target = OUT / "shots" / (label + ".png")
    while time.monotonic() < deadline:
        panel("shot", target)
        observed = classify(target, stage)
        pid = "" if stage == "home" else browser()
        log(label, observed, pid)
        valid = stage == "home" or (
            re.fullmatch(r"\d+ \d+", pid) and (owner is None or pid == owner)
        )
        current = (observed, pid)
        if current == previous:
            if observed == "health" or (owner and pid and pid != owner):
                raise RuntimeError(f"{label}: observed {current}, expected {owner}")
            if valid and (observed == stage or (allow_tip and observed == "tip")):
                return current
            if valid and allow_country and observed == "country-chooser":
                return current
        previous = current
    raise TimeoutError(f"{label}: no sustained match, last {previous}")


def act(owner, *args):
    """The last confirmed browser must still own its PID before every action."""
    if browser() != owner:
        raise RuntimeError("input withheld because the browser identity changed")
    panel(*args)


def mark(stage):
    """Bound cache costs by completed UI transitions, using the trace clock."""
    subprocess.run(
        ["sudo", "python3", "js/tools/safari_trace.py", "mark", stage], check=True
    )


def startup():
    """Wait for stable file use on the visible Home screen. Keep a CPU/IO timeline."""
    root = Path(os.environ["D"]) / "root"
    started = time.monotonic()
    previous = None
    next_sample = started
    while time.monotonic() - started < STARTUP_LIMIT:
        # Docker samples actual container use while the guest finishes startup.
        stats = subprocess.check_output(
            ["docker", "stats", "--no-stream", "--format", "{{json .}}", "idroid"],
            text=True, timeout=PANEL_TIMEOUT,
        )
        log("resources", json.loads(stats), "")
        if time.monotonic() < next_sample:
            continue
        # All original atimes were reset before boot. Exclude guest writes.
        rows = subprocess.check_output([
            "sudo", "find", str(root), "-xdev", "-type", "f",
            "-anewer", "out/t-boot", "!", "-newer", "out/t-boot", "-printf", "%i\\0",
        ])
        files = frozenset(rows.split(b"\0")) - {b""}
        now = time.monotonic()
        next_sample = now + SAMPLE_SECONDS
        log("original-files", len(files), "")
        if files != previous:
            previous = files
            stable = now
        elif files and now - stable >= QUIET_SECONDS:
            confirm("home", "home-settled")
            return
    raise TimeoutError("startup file activity did not settle")


def safari_icon(path):
    """Find the blue compass in the dock after removable apps change icon spacing.

    Check both the blue dial and red needle in the reference 1170x2532 panel.
    Ambiguous frames must not send a tap.
    """
    from PIL import Image

    with Image.open(path) as frame:
        if frame.size != (1170, 2532):
            raise ValueError(f"unexpected panel dimensions {frame.size}")
        pixels = frame.convert("RGB").load()
    blue, red = [], []
    for x in range(35, 1135, 3):
        for y in range(2260, 2450, 3):
            r, g, b = pixels[x, y]
            if b > 155 and b - r > 85 and b > g:
                blue.append(x)
            if r > 170 and r - b > 90 and r - g > 65:
                red.append(x)
    if not blue or not 120 <= max(blue) - min(blue) <= 215:
        raise ValueError("no single Safari dial in dock")
    center = (min(blue) + max(blue)) / 2
    if not any(abs(x - center) < 70 for x in red):
        raise ValueError("missing compass needle")
    return center / 1170


def navigate():
    """Called after panel startup. Coordinates use the recorded 1170 by 2532 layout."""
    confirm("home", "home-confirmed")
    mark("home")
    startup()
    mark("settled")
    (OUT / "t-safari").write_text(f"{int(time.time())}\n")
    panel("tap", safari_icon(OUT / "shots/home-settled.png"), 0.935)
    _, owner = confirm("safari", "m-safari")
    mark("safari")
    act(owner, "tap", 0.133, 0.604)
    state, _ = confirm("apple", "m-apple", owner, allow_country=True)
    if state == "country-chooser":
        # Preserve evidence before closing the banner on the 1170 x 2532 panel.
        (OUT / "shots/m-apple.png").replace(OUT / "shots/m-country.png")
        act(owner, "tap", 1102 / 1170, 220 / 2532)
        confirm("apple", "m-apple", owner)
    mark("apple")
    rows = [
        ("qwertyuiop", 1767, [68, 183, 298, 412, 527, 642, 757, 872, 987, 1101]),
        ("asdfghjkl", 1930, [125, 240, 355, 470, 585, 699, 814, 929, 1044]),
        ("zxcvbnm", 2093, [240, 355, 470, 585, 699, 814, 929]),
    ]
    keys = {k: (x, y) for letters, y, xs in rows for k, x in zip(letters, xs)}
    keys["."] = (900, 2255)
    for site in ("wikipedia.org", "youtube.com", "nytimes.com", "google.com"):
        act(owner, "tap", 0.5, 0.93)
        state, _ = confirm("keyboard", "m-bar-" + site, owner, allow_tip=True)
        if state == "tip":
            act(owner, "tap", 0.5, 0.943)
            confirm("keyboard", "m-kbd-" + site, owner)
        for letter in site:
            x, y = keys[letter]
            act(owner, "tap", x / 1170, y / 2532)
        act(owner, "tap", 1058 / 1170, 2255 / 2532)
        confirm(site, "m-" + site, owner)
        act(owner, "swipe", 0.5, 0.7, 0.5, 0.3, 0.6)
        act(owner, "shot", OUT / "shots" / f"m-{site}-scrolled.png")
        # A scroll can compact the bar (50576435517). Return to the top and
        # require the original page again before aiming at the full address field.
        if site != "google.com":
            act(owner, "swipe", 0.5, 0.3, 0.5, 0.8, 0.6)
            confirm(site, "m-return-" + site, owner)
        mark(site)
    if browser() != owner:
        raise RuntimeError("browser identity changed after last navigation")
    log("complete", "Google search homepage", owner)


if __name__ == "__main__":
    if len(sys.argv) == 3:
        print(classify(Path(sys.argv[2]), sys.argv[1]))
    elif sys.argv[1:] == ["drive"]:
        navigate()
    else:
        sys.exit("expected drive or STAGE SCREENSHOT")
