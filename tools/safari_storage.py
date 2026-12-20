# SPDX-License-Identifier: GPL-3.0-or-later
"""Measure lossless storage on a stopped ARM64 guest after real browsing.

Run from the packing workflow only. Independent frames cap each random read
at 256 KiB. Only aggregate lengths leave the runner. Every block must decode
byte-for-byte, including those absent from the trace. No files are replaced.
"""

import collections
import ctypes as c
import json
import os
from pathlib import Path
import stat
import sys

BLOCK = 256 * 1024
LEVEL = 12
CACHE = "private/preboot/Cryptexes/OS/System/Library/Caches/com.apple.dyld/"
LIB = c.CDLL("libzstd.so.1")
SIZE = c.c_size_t
ARGS = [c.c_void_p, SIZE, c.c_void_p, SIZE]
LIB.ZSTD_compressBound.argtypes = [SIZE]
LIB.ZSTD_compressBound.restype = SIZE
LIB.ZSTD_compress.argtypes = ARGS + [c.c_int]
LIB.ZSTD_compress.restype = SIZE
LIB.ZSTD_decompress.argtypes = ARGS
LIB.ZSTD_decompress.restype = SIZE
LIB.ZSTD_isError.argtypes = [SIZE]
LIB.ZSTD_isError.restype = c.c_uint


def measure(root, trace):
    touched = collections.defaultdict(set)
    for phase in json.loads(trace.read_bytes()):
        for row in phase["Files"]:
            for start, end in row["Runs"]:
                touched[row["Path"]].update(range(start // BLOCK, (end - 1) // BLOCK + 1))

    packed = c.create_string_buffer(LIB.ZSTD_compressBound(BLOCK))
    decoded = c.create_string_buffer(BLOCK)
    stats = collections.defaultdict(collections.Counter)
    seen = set()

    def fail(error):
        raise error

    for directory, _, names in os.walk(root, onerror=fail):
        for name in names:
            path = Path(directory) / name
            info = path.lstat()
            key = info.st_dev, info.st_ino
            if key in seen or not stat.S_ISREG(info.st_mode):
                continue
            seen.add(key)
            rel = str(path.relative_to(root))
            if rel.startswith(CACHE + "dyld_shared_cache"):
                group = "dyld"
            elif rel.startswith(("System/Library/", "Applications/", "usr/")):
                group = "system"
            else:
                continue
            counts = stats[group]
            counts["allocated"] += info.st_blocks * 512
            counts["files"] += 1
            with path.open("rb") as stream:
                index = 0
                while raw := stream.read(BLOCK):
                    n = LIB.ZSTD_compress(packed, len(packed), raw, len(raw), LEVEL)
                    if LIB.ZSTD_isError(n):
                        raise ValueError("compression failed")
                    size = LIB.ZSTD_decompress(decoded, BLOCK, packed, n)
                    if size != len(raw) or decoded[:size] != raw:
                        raise ValueError("incorrect decompressed bytes")
                    counts["original"] += size
                    counts["compressed"] += n
                    counts["frames"] += 1
                    if index in touched.get(rel, ()):
                        counts["touched_compressed"] += n
                    index += 1
                if stream.tell() != info.st_size:
                    raise ValueError("input changed")
    if stats["dyld"]["files"] != 82 or stats["dyld"]["original"] != 6249398272:
        raise ValueError("unexpected shared cache inventory for 24B156")
    print(json.dumps(dict(block=BLOCK, level=LEVEL, version=LIB.ZSTD_versionNumber(),
                          groups=stats), indent=2))


if __name__ == "__main__":
    measure(Path(sys.argv[1]), Path(sys.argv[2]))
