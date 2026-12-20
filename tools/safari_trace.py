# SPDX-License-Identifier: GPL-3.0-or-later
"""Collect file-backed cache fills on a disposable Linux runner, including read-ahead."""

import json
import os
import re
import stat
import sys
from pathlib import Path

TRACE = Path("/sys/kernel/tracing/instances/js-benchmark")
EVENT = TRACE / "events/filemap/mm_filemap_add_to_page_cache"
OUT = Path("out")
PHASES = ["home", "settled", "safari", "apple", "wikipedia.org", "youtube.com", "nytimes.com", "google.com"]
# 4 CPUs on the reference runner. Keep a bounded, isolated ring and reject overwrite.
BUFFER_KB = 65536
FILL = re.compile(r"dev (\d+):(\d+) ino ([0-9a-f]+).*?ofs=(\d+) order=(\d+)")


def inventory(root):
    """Match events by original (device, inode) even when staged apps move during boot."""
    index = {}
    for folder, dirs, names, fd in os.fwalk(root, onerror=raise_error):
        for name in names:
            info = os.stat(name, dir_fd=fd, follow_symlinks=False)
            if info.st_size and stat.S_ISREG(info.st_mode):
                key = (os.major(info.st_dev), os.minor(info.st_dev), info.st_ino)
                relative = os.path.relpath(os.path.join(folder, name), root)
                index.setdefault(key, (relative, info.st_size))
    if not index:
        raise ValueError("empty firmware root")
    return index


def raise_error(error):
    raise error


def start(root):
    """Inventory before boot. No global trace settings or host-wide tracing changes."""
    index = inventory(root)
    with Path("js-inodes.json").open("x") as stream:
        json.dump(list(index.items()), stream)
    TRACE.mkdir()
    (TRACE / "tracing_on").write_text("0")
    (TRACE / "buffer_size_kb").write_text(str(BUFFER_KB))
    (TRACE / "trace_clock").write_text("mono")
    (OUT / "event-format.txt").write_text((EVENT / "format").read_text())
    (EVENT / "enable").write_text("1")
    (TRACE / "tracing_on").write_text("1")
    print("tracing", len(index), "original files")


def finish():
    """Publish a phase only after confirming complete kernel buffers and ordered markers."""
    (TRACE / "tracing_on").write_text("0")
    (EVENT / "enable").write_text("0")
    stats = [p.read_text() for p in (TRACE / "per_cpu").glob("cpu*/stats")]
    (OUT / "trace-stats.txt").write_text("\n".join(stats))
    for report in stats:
        for field in ("overrun", "commit overrun", "dropped events"):
            match = re.search(rf"^{field}:\s*(\d+)", report, re.M)
            if not match or int(match[1]):
                raise RuntimeError(f"unreliable trace: {field}")
    if not stats:
        raise RuntimeError("no per-CPU counters")
    index = {tuple(k): v for k, v in json.loads(Path("js-inodes.json").read_text())}
    page = os.sysconf("SC_PAGE_SIZE")
    completed = []
    spans = {}
    with (TRACE / "trace").open(errors="replace") as stream:
        for line in stream:
            if "tracing_mark_write: JS/" in line:
                stage = line.split("tracing_mark_write: JS/")[1].strip()
                if stage != PHASES[len(completed)]:
                    raise RuntimeError(f"out of order marker {stage}")
                records = []
                for key, runs in spans.items():
                    path, size = index[key]
                    merged = []
                    for left, right in sorted(runs):
                        if merged and left <= merged[-1][1]:
                            merged[-1][1] = max(right, merged[-1][1])
                        else:
                            merged.append([left, right])
                    records.append({"Path": path, "Size": size, "Runs": merged})
                if not completed and not any("dyld_shared_cache" in r["Path"] for r in records):
                    raise RuntimeError("missing shared-cache boot evidence")
                completed.append({"Stage": stage, "Files": records})
                spans.clear()
                continue
            if "mm_filemap_add_to_page_cache:" not in line:
                continue
            event = FILL.search(line)
            if event is None:
                raise RuntimeError("unsupported event format, see event-format.txt")
            key = (int(event[1]), int(event[2]), int(event[3], 16))
            if key in index:
                offset = int(event[4])
                end = min(index[key][1], offset + (page << int(event[5])))
                if offset < end:
                    spans.setdefault(key, []).append((offset, end))
    (OUT / "phases.json").write_text(json.dumps(completed))
    print("captured", [(p["Stage"], len(p["Files"])) for p in completed])
    if len(completed) != len(PHASES):
        raise RuntimeError("partial capture only")


if __name__ == "__main__":
    if sys.argv[1] == "start":
        start(sys.argv[2])
    elif sys.argv[1] == "mark" and sys.argv[2] in PHASES:
        (TRACE / "trace_marker").write_text("JS/" + sys.argv[2] + "\n")
    elif sys.argv[1:] == ["finish"]:
        finish()
    else:
        sys.exit("expected start ROOT, mark STAGE or finish")
