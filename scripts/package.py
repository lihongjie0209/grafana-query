#!/usr/bin/env python3
"""Build release archives with the gq binary, README, and installable skill."""
import argparse
import hashlib
import os
from pathlib import Path
import re
import subprocess
import tarfile
import tempfile
import zipfile

ROOT = Path(__file__).resolve().parents[1]

def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument('--version', required=True)
    parser.add_argument('--output', type=Path, default=ROOT / 'dist')
    args = parser.parse_args()
    if not re.fullmatch(r'(?:\d+\.\d+\.\d+|dev)', args.version):
        parser.error('version must be X.Y.Z or dev')
    args.output.mkdir(parents=True, exist_ok=True)
    archives = []
    for system in ('linux', 'darwin', 'windows'):
        for arch in ('amd64', 'arm64'):
            name = f'gq_{args.version}_{system}_{arch}'
            with tempfile.TemporaryDirectory() as temp:
                binary = Path(temp) / ('gq.exe' if system == 'windows' else 'gq')
                env = dict(os.environ, GOOS=system, GOARCH=arch, CGO_ENABLED='0')
                subprocess.run(['go', 'build', '-trimpath', '-ldflags',
                                f'-s -w -X main.version={args.version}',
                                '-o', str(binary), './cmd/gq'], cwd=ROOT, env=env, check=True)
                files = [(binary, binary.name), (ROOT / 'README.md', 'README.md'),
                         (ROOT / 'skills/grafana-query/SKILL.md', 'skills/grafana-query/SKILL.md')]
                archive = args.output / (name + ('.zip' if system == 'windows' else '.tar.gz'))
                if system == 'windows':
                    with zipfile.ZipFile(archive, 'w', zipfile.ZIP_DEFLATED) as out:
                        for source, target in files:
                            out.write(source, target)
                else:
                    with tarfile.open(archive, 'w:gz') as out:
                        for source, target in files:
                            out.add(source, arcname=target)
                archives.append(archive)
                print(archive.name, flush=True)
    skill = args.output / f'grafana-query-skill_{args.version}.tar.gz'
    with tarfile.open(skill, 'w:gz') as out:
        out.add(ROOT / 'skills/grafana-query/SKILL.md', arcname='grafana-query/SKILL.md')
    archives.append(skill)
    with (args.output / 'SHA256SUMS').open('w') as out:
        for archive in sorted(archives):
            out.write(f'{hashlib.sha256(archive.read_bytes()).hexdigest()}  {archive.name}\n')

if __name__ == '__main__':
    main()
