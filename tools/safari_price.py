# SPDX-License-Identifier: GPL-3.0-or-later
"""Price guest cache fills via fwprep's own ZIP/AEA/APFS readers on the runner."""

import json
import os
import subprocess
from pathlib import Path

from safari_trace import OUT, PHASES


def union(spans):
    """Merge half-open offsets across checkpoints, counting shared metadata once."""
    merged = []
    for left, right in sorted(spans):
        if not 0 <= left < right:
            raise ValueError("invalid archive offset")
        if merged and left <= merged[-1][1]:
            merged[-1][1] = max(right, merged[-1][1])
        else:
            merged.append([left, right])
    return merged


def read_ranges(path):
    """Decode dmMerge's offset and length pairs. Reject empty phase reports."""
    spans = []
    for line in path.read_text().splitlines():
        start, length = map(int, line.split())
        # Keep the same numeric pair type as union's cumulative result.
        spans.append([start, start + length])
    if not spans:
        raise ValueError("empty phase report")
    return spans


def price():
    """Only price an ordered prefix. Preserve each completed phase on subsequent errors."""
    records = json.loads((OUT / "phases.json").read_text())
    if not records or [r["Stage"] for r in records] != PHASES[:len(records)]:
        raise ValueError("no valid phase sequence")
    packed = []
    previous = 0
    for record in records:
        stage = record["Stage"]
        folder = OUT / stage
        folder.mkdir()
        source = folder / "files.json"
        source.write_text(json.dumps(record["Files"]))
        env = dict(os.environ, JS_PHASE=str(source), JS_OUT=str(folder))
        with (folder / "test.log").open("x") as stream:
            subprocess.run(
                ["./dm.test", "-test.run", "^TestDownloadMeasure$", "-test.v"],
                env=env, stdout=stream, stderr=subprocess.STDOUT, check=True,
            )
        packed = union(packed + read_ranges(folder / "download-ranges.txt"))
        total = sum(end - start for start, end in packed)
        row = dict(stage=stage, cumulative=total, added=total - previous,
                   coverage=(folder / "download.txt").read_text().splitlines()[0])
        with (OUT / "replay.jsonl").open("a") as stream:
            print(json.dumps(row), file=stream)
        print(row, flush=True)
        previous = total
    if len(records) != len(PHASES):
        raise RuntimeError("partial diagnostic only")


if __name__ == "__main__":
    price()
