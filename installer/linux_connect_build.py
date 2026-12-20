"""Linux-only Connect compiler. Keep the existing Record ABI helper when reusing the 1.9.2 runtime."""

import os
import hashlib
from pathlib import Path
import sys
import tarfile
from installer.product_key_build import ProductKeyBuild

ROOT = Path(__file__).resolve().parents[1]
LIB = "libkienzledoku_product.so"


def compile_linux(out, key, archive):
    if (
        hashlib.sha256(archive.read_bytes()).hexdigest()
        != "5b29d1b6052197503e08b9ed8eb4a81f3ead9a5906f4c63354bfccbfaccb76ff"
    ):
        raise ValueError("Linux 1.9.2 Runtime-Prüfsumme falsch")
    with tarfile.open(archive) as t:
        lib = t.extractfile("kienzledoku-1.9.2-linux-x86_64/" + LIB).read()
    if (
        hashlib.sha256(lib).hexdigest()
        != "c58c29d19a811551f5cbef3e21bc541101d9812f5d8b45e84d3aa4cd23136f09"
    ):
        raise ValueError("Unerwartete Bibliothek")
    out.mkdir(exist_ok=True, parents=True)
    with ProductKeyBuild(key, ROOT) as product:
        env = dict(
            os.environ,
            GOOS="linux",
            GOARCH="amd64",
            CGO_ENABLED="0",
            GOCACHE=str(product.path / "cache"),
        )
        product.run(
            [
                "go",
                "build",
                "-buildvcs=false",
                "-mod=readonly",
                "-trimpath",
                "-ldflags=-s -w",
                "-overlay",
                product.overlay,
                "-o",
                out / "kienzleconnect",
                ".",
            ],
            cwd=ROOT / "connect",
            env=env,
        )
        (out / LIB).write_bytes(lib)
        for file in (out / LIB, out / "kienzleconnect"):
            product.check_file(file)
            if file.read_bytes()[:6] != b"\x7fELF\x02\x01" or file.read_bytes()[18:20] != b"\x3e\x00":
                raise ValueError("Linux x86_64 fehlt")
        product.check_tree(ROOT / "connect")
    print("Connect • Linux x86_64 • Klartextprüfung OK")


if __name__ == "__main__":
    compile_linux(*(Path(i).resolve() for i in sys.argv[1:]))
