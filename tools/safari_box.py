# SPDX-License-Identifier: GPL-3.0-or-later
"""Publish a completed -prepare-box root as independent encrypted chunks."""
import base64
import gzip
import hashlib
import json
import os
from pathlib import Path
import stat
import sys

from cryptography.hazmat.primitives.ciphers.aead import AESGCM


def publish(root, out, code):
    if not (root / ".box-tree").is_file():
        raise ValueError("Incomplete preparation")
    out.mkdir()
    key = os.urandom(16)
    with open(os.open(code, os.O_CREAT | os.O_EXCL | os.O_WRONLY, 0o600), "wb") as f:
        f.write(base64.urlsafe_b64encode(key).rstrip(b"="))
        f.flush()
        os.fsync(f.fileno())
    cipher = AESGCM(key)

    def seal(name, data):
        nonce = os.urandom(12)
        blob = nonce + cipher.encrypt(nonce, data, name.encode())
        (out / name).write_bytes(blob)
        return hashlib.sha256(blob).hexdigest()

    entries, chunks, seen = [], [], {}
    buf = bytearray()

    def flush():
        chunks.append(hashlib.sha256(buf).hexdigest())
        seal(str(len(chunks)), bytes(buf))
        buf.clear()

    for parent, dirs, files in os.walk(root, onerror=raise_error):
        dirs.sort()
        for name in dirs + sorted(files):
            path = Path(parent, name)
            s = path.lstat()
            e = dict(path=str(path.relative_to(root)), mode=stat.S_IMODE(s.st_mode))
            entries.append(e)
            if stat.S_ISLNK(s.st_mode):
                e["link"] = os.readlink(path)
                continue
            attrs = {k: base64.b64encode(os.getxattr(path, k)).decode()
                     for k in os.listxattr(path) if k.startswith("user.")}
            if attrs:
                e["attrs"] = attrs
            if stat.S_ISDIR(s.st_mode):
                e["dir"] = True
                continue
            if not stat.S_ISREG(s.st_mode):
                raise ValueError(path)
            inode = (s.st_dev, s.st_ino)
            if inode in seen:
                e["hard"] = seen[inode]
                continue
            seen[inode] = e["path"]
            e["size"] = s.st_size
            with path.open("rb") as f:
                while data := f.read(4194304 - len(buf)):
                    buf.extend(data)
                    if len(buf) == 4194304:
                        flush()
                if f.tell() != s.st_size:
                    raise ValueError(path)
    if buf:
        flush()
    index = json.dumps(dict(entries=entries, chunks=chunks), ensure_ascii=False).encode()
    digest = seal("index", gzip.compress(index, compresslevel=3))
    total = sum(p.stat().st_size for p in out.iterdir())
    print(digest, total, len(entries), len(chunks), len(index))
    if total > 3900000000:
        raise ValueError("Exceeds approved transfer")


def raise_error(error):
    raise error


if __name__ == "__main__":
    publish(*map(Path, sys.argv[1:]))
