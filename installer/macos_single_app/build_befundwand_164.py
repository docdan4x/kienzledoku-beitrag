"""Assemble the universal 1.6.4 workplace app from the verified 1.6.3 runtime."""
from pathlib import Path
import hashlib
import json
import plistlib
import shutil
import subprocess
import sys
import tempfile

PREVIOUS = '5337eb8415c5e41656ddc07147d80a0e8af1a8af58bf6ba00cfdfde4f7ebb173'
NAME = 'KienzleDoku Befundwand.app'


def run(*args):
    subprocess.run(args, check=True)


def sha(path):
    with path.open('rb') as f:
        return hashlib.file_digest(f, 'sha256').hexdigest()


def build(folder):
    src = folder/'befundwand-1.6.4'
    old = folder/'befundwand-1.6.3-macos-universal'/(NAME+'.zip')
    target = folder/'befundwand-1.6.4-macos-universal'
    if target.exists() or sha(old) != PREVIOUS:
        raise ValueError('Ziel belegt oder unerwartete Mac-Laufzeit.')
    with tempfile.TemporaryDirectory() as temp:
        tmp = Path(temp)
        run('ditto', '-x', '-k', old, tmp)
        app = tmp/NAME
        run('codesign', '--verify', '--all-architectures', '--strict', '--deep', app)
        res = app/'Contents/Resources'
        # Only include the established workstation file set. No Linux service,
        # developer scripts, model data or runtime files from another machine.
        changed = []
        count = 0
        for path in sorted(res.rglob('*')):
            rel = path.relative_to(res)
            if rel.parts[0] in ('arm64','x86_64','app.icns','start.py') or path.is_dir():
                continue
            original = src/rel
            if (path.is_symlink() or original.is_symlink() or not original.is_file()
                    or not original.resolve().is_relative_to(src.resolve())):
                raise ValueError(rel)
            prior = path.read_bytes()
            updated = original.read_bytes()
            if prior != updated:
                if prior.replace(b'1.6.3', b'1.6.4') != updated:
                    raise ValueError('Unerwartete Funktionsänderung: '+str(rel))
                changed.append(str(rel))
                path.write_bytes(updated)
            count += 1
        if count != 221 or len(changed) != 6:
            raise ValueError('Unerwarteter Umfang des Mac-Moduls.')
        print('Mac workplace files',count,'version changes',changed)
        plist = app/'Contents/Info.plist'
        info = plistlib.loads(plist.read_bytes())
        if info['CFBundleIdentifier'] != 'de.kienzledoku.befundwand.local' or info['CFBundleShortVersionString'] != '1.6.3':
            raise ValueError('Falsche Mac-App.')
        info.update(CFBundleVersion='1.6.4',CFBundleShortVersionString='1.6.4')
        plist.write_bytes(plistlib.dumps(info))
        executable = app/'Contents/MacOS'/info['CFBundleExecutable']
        for arch in ['arm64','x86_64']:
            run('lipo','-verify_arch',arch,executable)
            for lib in (res/arch).rglob('*'):
                if lib.suffix in ('.so','.dylib'):
                    run('lipo','-verify_arch',arch,lib)
        run('codesign','--force','--sign','-',app)
        run('codesign','--verify','--all-architectures','--deep','--strict',app)
        run(executable,'--check')
        archive = tmp/(NAME+'.zip')
        run('ditto','-c','-k','--norsrc','--noextattr','--keepParent',app,archive)
        digest = sha(archive)
        entry = dict(name=NAME,identifier=info['CFBundleIdentifier'],version='1.6.4',
                     executable=executable.name,sha256=digest)
        target.mkdir()
        shutil.copyfile(archive,target/archive.name)
        if sha(target/archive.name)!=digest:
            raise ValueError('Abweichende Kopie.')
        (target/'befundwand.json').write_text(json.dumps({'befundwand':entry},indent=2)+'\n')
        (target/'SHA256SUMS').write_text(digest+'  '+archive.name+'\n')
        print('Befundwand 1.6.4',digest)


if __name__ == '__main__':
    build(Path(sys.argv[1]).resolve())
