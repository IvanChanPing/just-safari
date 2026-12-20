# SPDX-License-Identifier: GPL-3.0-or-later
"""Decode GitHub measurement artifacts for safari_inventory.rt. No device access."""
import gzip
import json
import re
import sys
import zipfile
from pathlib import Path

root, apk = map(Path, sys.argv[1:])
def emit(*fields):
    print(*(str(x).replace('\t', '%09').replace('\r', '%0D').replace('\n', '%0A') for x in fields), sep='\t')

def lines(name):
    return (root / name).read_text(errors='replace').splitlines()

for line in lines('docker.log'):
    if line.startswith('JS_EXEC '):
        emit('exec', *line.split(' ', 3)[1:])
    elif line.startswith('JS_EDGE '):
        emit('edge', *line.split()[1:])
for line in lines('app-trim.txt')[1:]:
    fields = line.split('\t')
    assert len(fields) == 6
    emit('job', *fields)
for group in json.loads((root / 'phases.json').read_text()):
    for item in group['Files']:
        emit('fill', group['Stage'], 'root/' + item['Path'].lstrip('/'), item['Size'], json.dumps(item['Runs']))
for phase in ('pre', 'post'):
    with gzip.open(root / (phase + '.blocks.gz'), 'rb') as data:
        for record in data.read().split(b'\0'):
            if record:
                emit(phase, *record.decode(errors='backslashreplace').split(' ', 5))
for span in lines('requested-spans.txt'):
    emit('range', *span.split('-'))
with zipfile.ZipFile(apk) as archive:
    for info in archive.infolist():
        emit('apk', info.compress_size, info.file_size, info.filename)
received = re.search(r'Safari ranges: requests=\d+ received=(\d+)', (root / 'install.log').read_text()).group(1)
emit('check', lines('pre.bytes')[0].split()[0], lines('post.bytes')[0].split()[0], apk.stat().st_size, received)
