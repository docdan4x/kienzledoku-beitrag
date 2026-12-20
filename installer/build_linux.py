#!/usr/bin/env python3
"""Stage Linux installers for verification; publish only the verified stage."""
import argparse
from datetime import datetime, timezone
import hashlib
import json
import os
from pathlib import Path
import re
import shutil
import subprocess
import sys
import tarfile
import tempfile

ROOT = Path(__file__).resolve().parents[1]
sys.path.insert(0, str(ROOT))
from installer.build_desktop import copy
from installer.linux_cli import VERSION
from installer.product_key_build import ProductKeyBuild


def stamp_linux_versions(payload):
    # These sources are also shipped by other platforms with their own releases.
    fields = {
        'kienzledoku_config.py': r"(?m)^RECORD_VERSION = '(\d+\.\d+(?:\.\d+)?)'$",
        'server-windows/linux/runtime/kienzledoku_commander/benchmark.py': r"(?m)^VERSION = '(\d+\.\d+(?:\.\d+)?)'$",
        'kienzledoku_linux_runtime.py': r"'kienzledoku-installer/(\d+\.\d+(?:\.\d+)?)'",
        'server-windows/linux/kienzledoku_linux_runtime.py': r"'kienzledoku-installer/(\d+\.\d+(?:\.\d+)?)'",
    }
    for name, pattern in fields.items():
        path = payload / name
        source = path.read_text(encoding='utf-8')
        matches = list(re.finditer(pattern, source))
        if len(matches) != 1:
            raise ValueError(f'Linux-Versionsangabe in {name} nicht eindeutig.')
        start, end = matches[0].span(1)
        path.write_text(source[:start] + VERSION + source[end:], encoding='utf-8')


def stage(output, modules, connect_dir, key_file):
    from installer.runtime_contract import check
    check(ROOT)
    native=(ROOT/'native/KienzledokuWindowLinux.c').read_text(encoding='utf-8')
    if f'"kienzledoku record {VERSION}"' not in native or f'"kienzledoku-record/{VERSION}"' not in native:
        raise ValueError('Native Linux-Versionsanzeige passt nicht zu '+VERSION)
    payload = output / f'kienzledoku-{VERSION}-linux-x86_64'
    if payload.exists():
        raise FileExistsError('Prüfverzeichnis existiert bereits.')
    payload.mkdir(parents=True)
    for path in ROOT.glob('kienzledoku*.py'):
        copy(path, payload/path.name)
    for name in ('LICENSE', 'assets', 'native/KienzledokuWindowLinux.c', 'linux',
                 'install_linux.sh', 'uninstall_linux.sh', 'build_native_window_linux.sh',
                 'start_kienzledoku_asr.sh', 'requirements-asr-client.txt',
                 'prompt_documentation.txt', 'config.example.toml', 'installer/linux_cli.py',
                 'installer/linux_server.py', 'installer/linux_uninstall.py', 'installer/models.json',
                 'server-windows/linux', 'server-windows/models.json', 'server-windows/audio-files.json', 'server-windows/audio-turbo-files.json',
                 'server-windows/VERSION', 'examples', 'docs/connect-2.0.md', 'docs/connect-datenpflege.md', 'docs/universal.md'):

        copy(ROOT/name, payload/name)
    for item in (ROOT/'installer').glob('linux_*.py'):
        if item.name not in ('linux_connect_build.py','linux_catalog.py','linux_validate.py'):
            copy(item, payload/'installer'/item.name)
    for extra in ('kienzledoku-record.icns','kienzledoku-record.ico'):
        (payload/'assets'/extra).unlink(missing_ok=True)
    copy(ROOT/'connect/ui/connect.svg',payload/'assets/kienzledoku-connect.svg')
    copy(ROOT/'connect/ui/go-qrcode-LICENSE.txt',payload/'licenses/go-qrcode.txt')
    copy(ROOT/'linux/go-toml-LICENSE.txt',payload/'licenses/go-toml.txt')
    from installer.bench_bundle import include
    include('linux',payload)
    copy(ROOT/'linux/VERSION', payload/'server-windows/VERSION')
    copy(ROOT/'linux/README.md', payload/'README.md')
    copy(ROOT/'LICENSE', payload/'server-windows/LICENSE')
    stamp_linux_versions(payload)
    (payload/'installer/__init__.py').touch()
    for name in ('kienzleconnect','libkienzledoku_product.so'):
        copy(connect_dir/name,payload/name)
    (payload/'release.json').write_text(json.dumps({'manufacturer_key':'production'}))
    from installer.linux_catalog import freeze, seal
    freeze(payload,modules)
    seal(payload)
    with ProductKeyBuild(key_file, ROOT) as product:
        product.check_tree(payload)
        for file in (payload/'modules').glob('*.tar.gz'):
            with tarfile.open(file) as compressed:
                for member in compressed:
                    if member.isfile():
                        temp=product.path/'scan'
                        temp.write_bytes(compressed.extractfile(member).read())
                        product.check_file(temp)
    for path in payload.rglob('*.py'):
        compile(path.read_bytes(),str(path),'exec')
    subprocess.run(['bash',str(payload/'install_linux.sh'),'--self-test'],check=True,
                   env=dict(os.environ,PYTHONDONTWRITEBYTECODE='1'))
    manifest = {'version':VERSION,'manufacturer_key':'production' if key_file else 'demo',
                'stage':str(payload),'built_at':datetime.now(timezone.utc).isoformat(),
                'plaintext_scan':bool(key_file)}
    # Bind later publication to the exact files exercised by target-host tests.
    manifest['files'] = {str(p.relative_to(payload)):hashlib.sha256(p.read_bytes()).hexdigest()
                         for p in sorted(payload.rglob('*')) if p.is_file()}
    (output/'stage.json').write_text(json.dumps(manifest,indent=2)+'\n')
    print(payload)
    return payload


def publish(stage_manifest, validation, output):
    meta=json.loads(stage_manifest.read_text());payload=Path(meta['stage'])
    evidence=json.loads(validation.read_text())
    if meta['version']!=VERSION or evidence.get('version')!=VERSION or evidence.get('passed') is not True:
        raise ValueError('Prüfnachweis für diese Version fehlt.')
    actual={str(p.relative_to(payload)):hashlib.sha256(p.read_bytes()).hexdigest()
            for p in sorted(payload.rglob('*')) if p.is_file()}
    if actual!=meta['files']:
        raise ValueError('Nutzlast hat sich seit dem Prüfaufbau geändert.')
    if evidence.get('files')!=actual:
        raise ValueError('Die auf dem Zielsystem geprüfte Nutzlast stimmt nicht überein.')
    output.mkdir(parents=True,exist_ok=True)
    archive=output/(payload.name+'.tar.gz')
    if archive.exists():
        raise FileExistsError('Diese Version ist bereits bereitgestellt.')
    with tempfile.TemporaryDirectory(dir=output) as temp:
        candidate=Path(temp)/archive.name
        with tarfile.open(candidate,'w:gz') as handle: handle.add(payload,arcname=payload.name)
        with tarfile.open(candidate) as handle:
            for member in handle.getmembers():
                if member.name.startswith('/') or '..' in Path(member.name).parts or member.issym() or member.islnk():
                    raise ValueError('Ungültiger Archivpfad.')
                if member.isfile():
                    relative=str(Path(member.name).relative_to(payload.name))
                    if hashlib.sha256(handle.extractfile(member).read()).hexdigest()!=actual[relative]:
                        raise ValueError('Veränderte Archivdatei.')
        # Exclusive creation: never overwrite a previously published artifact.
        with archive.open('xb') as target, candidate.open('rb') as source: shutil.copyfileobj(source,target)
    digest=hashlib.sha256(archive.read_bytes()).hexdigest()
    archive.with_suffix(archive.suffix+'.sha256').write_text(digest+'  '+archive.name+'\n')
    meta.update(archive=str(archive),sha256=digest,bytes=archive.stat().st_size,validation=evidence)
    (output/f'build-{VERSION}.json').write_text(json.dumps(meta,indent=2)+'\n')
    print(archive)


if __name__=='__main__':
    parser=argparse.ArgumentParser();sub=parser.add_subparsers(dest='command',required=True)
    create=sub.add_parser('stage');create.add_argument('--output',type=Path,required=True)
    create.add_argument('--modules',type=Path,required=True)
    create.add_argument('--connect-dir',type=Path,required=True)
    create.add_argument('--product-key-file',type=Path,required=True)
    test=sub.add_parser('test-package')
    test.add_argument('--manifest',type=Path,required=True)
    test.add_argument('--output',type=Path,required=True)
    release=sub.add_parser('publish');release.add_argument('--manifest',type=Path,required=True)
    release.add_argument('--validation',type=Path,required=True);release.add_argument('--output',type=Path,default=ROOT/'dist/linux')
    args=parser.parse_args()
    if args.command=='stage':stage(args.output,args.modules,args.connect_dir,args.product_key_file)
    elif args.command=='test-package':
        from installer.linux_validate import local_package
        local_package(args.manifest,args.output)
    else:publish(args.manifest,args.validation,args.output)
