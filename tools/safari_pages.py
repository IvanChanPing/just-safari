# SPDX-License-Identifier: GPL-3.0-or-later
"""CI only. Test coverage of a captured page set before designing a lazy loader.

Never use these sparse copies in the APK. Holes read as zero. Keep original
files outside the guest for the life of this isolated job. Inspect page-trial.txt
and the unchanged navigation checks together.
"""

import hashlib
import json
import os
from pathlib import Path
import re
import sys


def selection(trace):
    raw = trace.read_bytes()
    if hashlib.sha256(raw).hexdigest() != "10f5059c6c53ba1d0567e7c7b6d1a2b5736cc0007766dd91dbf47789843c8dc4":
        raise ValueError("unrecognized trace")
    files = {}
    for phase in json.loads(raw):
        for item in phase["Files"]:
            name = item["Path"]
            if not re.fullmatch(r"private/preboot/Cryptexes/OS/System/Library/Caches/com\.apple\.dyld/dyld_shared_cache_arm64e(?:\.\d+(?:\.dyld[a-z]+)?)?", name):
                continue
            size, ranges = files.setdefault(name, (item["Size"], []))
            if size != item["Size"]:
                raise ValueError(name)
            for start, end in item["Runs"]:
                if not 0 <= start < end <= size:
                    raise ValueError(name)
                ranges.append((start, end))
    # DriverKit's separate atlas also appears in the trace, outside this directory.
    if len(files) != 82:
        raise ValueError("incomplete cache inventory")
    return files


def trial(root, trace, backup):
    root = root.resolve(strict=True)
    files = selection(trace)
    directory = root / "private/preboot/Cryptexes/OS/System/Library/Caches/com.apple.dyld"
    actual = {str(p.relative_to(root)) for p in directory.glob("dyld_shared_cache*")}
    if actual != set(files):
        raise ValueError("installed files differ from traced inventory")
    backup.mkdir(mode=0o700)
    for name, (size, ranges) in files.items():
        src = root / name
        if src.resolve(strict=True) != src or src.stat().st_size != size:
            raise ValueError(name)
        tmp = src.with_name(src.name + ".trial")
        with src.open("rb") as original, tmp.open("xb") as copy:
            copy.truncate(size)
            for start, end in sorted(ranges):
                original.seek(start)
                chunk = original.read(end - start)
                if len(chunk) != end - start:
                    raise IOError(name)
                copy.seek(start)
                copy.write(chunk)
            copy.flush()
            os.fsync(copy.fileno())
        tmp.chmod(src.stat().st_mode & 0o777)
        os.link(src, backup / src.name)
        tmp.replace(src)


if __name__ == "__main__":
    trial(*map(Path, sys.argv[1:]))
