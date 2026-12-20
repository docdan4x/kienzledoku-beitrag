"""Small isolated copy step. No imports from the downloaded tree as administrator."""

import hashlib
import json
import os
from pathlib import Path
import tempfile
import sys


def digest(b):
    return hashlib.sha256(b).hexdigest()


def read(path):
    if path.is_symlink() or not path.is_file():
        raise ValueError("Keine reguläre Paketdatei.")
    return path.read_bytes()


def verify_parent(parent):
    parent.mkdir(parents=True, exist_ok=True)
    for p in (parent, *parent.parents):
        if p.is_symlink() or p.stat().st_uid or p.stat().st_mode & 0o022:
            raise ValueError("Ungeschützter Installationspfad.")


def stage(source, expected, parent):
    index = read(source / "files.json")
    if digest(index) != expected:
        raise ValueError("Prüfliste wurde verändert.")
    target = parent / expected
    verify_parent(parent)
    if target.is_symlink():
        raise ValueError("Ungültiger Zielordner.")
    new = not target.exists()
    with tempfile.TemporaryDirectory(dir=parent) as tmp:
        dest = Path(tmp) / "payload" if new else target
        if new:
            dest.mkdir(mode=0o755)
        entries = json.loads(index)
        entries["files.json"] = [expected, False]
        if not new and (
            any(p.is_symlink() for p in dest.rglob("*"))
            or {str(p.relative_to(dest)) for p in dest.rglob("*") if p.is_file()} != set(entries)
        ):
            raise ValueError("Paketordner enthält zusätzliche oder fehlende Dateien. Bestand prüfen und das unveränderte Komplettpaket verwenden.")
        for name, (checksum, executable) in entries.items():
            if Path(name).is_absolute() or ".." in Path(name).parts or not name:
                raise ValueError("Ungültiger Installationspfad.")
            data = read((source if new else dest) / name)
            if digest(data) != checksum:
                raise ValueError("Veränderte Datei im Paket: " + name)
            if new:
                path = dest / name
                path.parent.mkdir(parents=True, exist_ok=True)
                with path.open("xb") as f:
                    f.write(data)
                    os.fchmod(f.fileno(), 0o755 if executable else 0o644)
        if new:
            dest.rename(target)


if __name__ == "__main__":
    os.umask(0o022)
    stage(Path(sys.argv[1]), sys.argv[2], Path("/opt/kienzledoku-installer/releases"))
