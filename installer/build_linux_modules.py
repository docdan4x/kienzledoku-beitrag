"""Rebuild Linux adapters from the specified local project checkouts."""

import argparse
import hashlib
import json
from pathlib import Path
import shutil
import subprocess
import sys
import tempfile


def digest(path):
    return hashlib.sha256(path.read_bytes()).hexdigest()


def befundwand(base, dest, role):
    # The Linux catalogue verifies the approved rebuild by role and SHA-256.
    name = f"kienzledoku-befundwand-1.6.4-linux-x86_64-{role}.tar.gz"
    source = base / "_kienzledoku-browse/befundwand-1.6.4-linux-x86_64" / name
    shutil.copyfile(source, dest / name)


def datenpflege(source, destination):
    """Build the shared 1.1 server with the Linux practice access rules."""
    patch = Path(__file__).with_name("datenpflege-1.1-linux.patch")
    with tempfile.TemporaryDirectory() as path:
        root = Path(path)
        for folder in ("bin", "server", "docs", "packaging"):
            shutil.copytree(source / folder, root / folder, symlinks=True,
                            ignore=shutil.ignore_patterns("__pycache__", ".DS_Store"))
        for name in ("module.json", "install_linux.sh"):
            shutil.copyfile(source / name, root / name)
        subprocess.run(["patch", "-p1", "-F", "0", "-i", str(patch.resolve())],
                       cwd=root, check=True)
        subprocess.run([sys.executable, "-B", "packaging/build_linux.py",
                        "--out", destination.resolve()], cwd=root, check=True)


def build(base, out):
    modules = out / "modules"
    modules.mkdir(exist_ok=True, parents=True)
    prov = out / "provenance"
    prov.mkdir(exist_ok=True)
    for project, script, name, args in (
        ("kienzledoku-ocr", "scripts/package-ocr-server.py", "ocr", ["--output"]),
        ("t2med-sumup", "scripts/payload.py", "sumup", []),
    ):
        subprocess.run(
            [sys.executable, "-B", script, *args, prov / name], cwd=base.parent / project, check=True
        )
    datenpflege(base.parent / "t2med-self-checkin/kienzledoku-datenpflege", prov / "datenpflege")
    gather(base, out)


def gather(base, out):
    modules = out / "modules"
    prov = out / "provenance"
    for name in ("ocr", "sumup", "datenpflege", "sms"):
        folder = base / "dist/kienzledoku-sms-2.1.2" if name == "sms" else prov / name
        (catalog,) = folder.glob("*.json")
        info = json.loads(catalog.read_bytes())
        if isinstance(info, list):
            (info,) = [v for v in info if v["os"] == "linux"]
        (item,) = [
            v
            for v in info.get("artifacts", info.get("packages", [info]))
            if v.get("kind", "module") == "module"
        ]
        src = folder / item["file"]
        if (
            src.parent != folder
            or src.is_symlink()
            or item["sha256"] != digest(src)
            or src.stat().st_size != item["size"]
        ):
            raise ValueError("Falscher Lieferstand: " + name)
        shutil.copyfile(src, modules / src.name)
    for role in ["server", "workstation"]:
        befundwand(base, modules, role)
    (diktat,) = (base / "dist/kienzledoku-diktat-linux-1.0.1").glob("*-Linux.tar.gz")
    shutil.copyfile(diktat, modules / diktat.name)
    print("Linux-Pakete:", len(list(modules.glob("*.tar.gz"))))


if __name__ == "__main__":
    p = argparse.ArgumentParser()
    p.add_argument("base", type=Path)
    p.add_argument("output", type=Path)
    a = p.parse_args()
    build(a.base.resolve(), a.output.resolve())
