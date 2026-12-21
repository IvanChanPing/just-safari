#!/usr/bin/env python3
# SPDX-License-Identifier: GPL-3.0-or-later
# trim-root.py [--measure] ROOT KEEPLIST - make an installed root look like a phone install of KEEPLIST (docs/phone-keep-files.txt).
# SCRIPTLOOKUP_OK: os.walk / os.truncate on a root, same file-list format as lazy-boot's read-files.txt
#
# Every regular file NOT on the list keeps its name and size but loses its bytes (truncated to 0 and back to its size:
# a sparse file, no disk blocks), so nothing iOS only stats goes missing and only listed files hold data. The shared cache
# directory is skipped (lazy pieces come from the filler). Folder names that look like UUIDs match any UUID, because an
# install names app containers anew each time; containermanagerd's
# deleting.XXXXXX folders likewise match any suffix. Prints what it emptied and the root's real disk use before and after.
import os
import re
import subprocess
import sys

UUID = re.compile(r"^[0-9A-Fa-f]{8}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{4}-[0-9A-Fa-f]{12}$")
# containermanagerd parks containers in System/Dead/deleting.<6 random chars> (run 50896386710 read 43 metadata plists there)
DELETING = re.compile(r"^deleting\.[0-9A-Za-z]{6}$")
CACHE = "private/preboot/Cryptexes/OS/System/Library/Caches/com.apple.dyld"


def norm(rel):
    return "/".join("*" if UUID.match(p) else "deleting.*" if DELETING.match(p) else p for p in rel.split("/"))


def du(path):
    return int(subprocess.run(["du", "-sxb", "--apparent-size", path], capture_output=True, text=True).stdout.split()[0]), \
        int(subprocess.run(["du", "-sxB1", path], capture_output=True, text=True).stdout.split()[0])


def blocks(root, keep):
    """Where the root's disk blocks are (st_blocks: contents and a separate xattr block alike), hard links counted once."""
    n, b, seen = {}, {}, set()
    for d, _, files in os.walk(root):
        rel_d = os.path.relpath(d, root)
        cache = rel_d == CACHE or rel_d.startswith(CACHE + "/")
        for p, kind in [(d, "folders")] + [(os.path.join(d, f), None) for f in files]:
            st = os.lstat(p)
            if (st.st_dev, st.st_ino) in seen:
                continue
            seen.add((st.st_dev, st.st_ino))
            if kind is None:
                rel = os.path.normpath(os.path.join(rel_d, os.path.basename(p)))
                kind = "cache" if cache else "links" if os.path.islink(p) else "kept files" if norm(rel) in keep else "other files"
            n[kind] = n.get(kind, 0) + 1
            b[kind] = b.get(kind, 0) + st.st_blocks * 512
    return ", ".join(f"{k} {n[k]}: {b[k] / 2**20:.1f} MiB" for k in sorted(n))


def main():
    args = [a for a in sys.argv[1:] if a != "--measure"]
    root, keeplist = args
    keep = {norm(l.strip()) for l in open(keeplist) if l.strip() and not l.startswith("#")}
    if "--measure" in sys.argv:  # only say where the blocks are (after a boot), change nothing
        print(f"disk blocks: {blocks(root, keep)}")
        return
    _, used_before = du(root)
    emptied = emptied_bytes = kept = kept_bytes = 0
    for d, dirs, files in os.walk(root):
        rel_d = os.path.relpath(d, root)
        if rel_d == CACHE or rel_d.startswith(CACHE + "/"):
            dirs[:] = []
            continue
        for f in files:
            p = os.path.join(d, f)
            if os.path.islink(p) or not os.path.isfile(p):
                continue
            rel = os.path.normpath(os.path.join(rel_d, f))
            size = os.path.getsize(p)
            if norm(rel) in keep:
                kept += 1
                kept_bytes += size
            elif size > 0:
                os.truncate(p, 0)
                os.truncate(p, size)
                emptied += 1
                emptied_bytes += size
    _, used_after = du(root)
    print(f"trim: kept {kept} files ({kept_bytes / 2**20:.1f} MiB), emptied {emptied} files ({emptied_bytes / 2**20:.1f} MiB)")
    print(f"trim: root disk use {used_before / 2**20:.1f} MiB -> {used_after / 2**20:.1f} MiB (cache pieces included)")
    print(f"trim: disk blocks: {blocks(root, keep)}")


main()
