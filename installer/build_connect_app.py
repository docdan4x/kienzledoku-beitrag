"""Build only the standalone macOS Connect app. No installation or registration."""
import argparse
from contextlib import nullcontext
import os
from pathlib import Path
import plistlib
import re
import shutil
import subprocess
import tempfile

from product_key_build import ProductKeyBuild

ROOT = Path(__file__).resolve().parents[1]
VERSION = re.search(r'const version = "([0-9.]+)"', (ROOT / 'connect/config.go').read_text())[1]

def build(output, key):
    destination = output / 'KienzleDoku Connect.app'
    output.mkdir(exist_ok=True, parents=True)
    if destination.exists():
        raise FileExistsError(destination)
    with tempfile.TemporaryDirectory(dir=output) as temp:
        stage = Path(temp)
        app = stage / destination.name
        contents = app / 'Contents'
        binary = contents / 'MacOS/kienzleconnect'
        binary.parent.mkdir(parents=True)
        (contents / 'Resources').mkdir()
        shutil.copyfile(ROOT / 'assets/kienzledoku-connect.icns', contents / 'Resources/connect.icns')
        info = dict(CFBundleName='KienzleDoku Connect', CFBundleIdentifier='de.kienzledoku.connect.unified',
                    CFBundlePackageType='APPL', CFBundleIconFile='connect.icns',
                    CFBundleExecutable=binary.name, CFBundleShortVersionString=VERSION,
                    CFBundleVersion=VERSION, LSMinimumSystemVersion='11.0', LSUIElement=True,
                    NSHighResolutionCapable=True,
                    NSMicrophoneUsageDescription='Record benötigt das Mikrofon für die Aufnahme.',
                    NSLocalNetworkUsageDescription='Connect verbindet die eingerichteten Module mit T2med im Praxisnetz.',
                    CFBundleURLTypes=[dict(CFBundleTypeRole='Viewer', CFBundleURLName='KienzleDoku Connect',
                                           CFBundleURLSchemes=['kienzledoku'])])
        (contents / 'Info.plist').write_bytes(plistlib.dumps(info))
        with ProductKeyBuild(key, ROOT) if key else nullcontext(None) as private:
            for arch in ['arm64', 'amd64']:
                env = dict(os.environ, GOARCH=arch, GOOS='darwin', CGO_ENABLED='1',
                           CGO_CFLAGS='-O2 -g -mmacosx-version-min=11.0',
                           CGO_LDFLAGS='-O2 -g -mmacosx-version-min=11.0',
                           MACOSX_DEPLOYMENT_TARGET='11.0')
                args = ['go','build','-mod=readonly','-buildvcs=false','-trimpath','-ldflags=-s -w','-o',stage/arch]
                if private:
                    env['GOCACHE'] = str(private.path / 'go-cache')
                    private.run([*args,'-overlay',private.overlay,'.'],cwd=ROOT/'connect',env=env)
                else:
                    subprocess.run([*args,'.'],cwd=ROOT/'connect',env=env,check=True)
            subprocess.run(['lipo','-create',stage/'amd64',stage/'arm64','-output',binary],check=True)
            subprocess.run(['codesign','--force','--sign','-',app],check=True)
            subprocess.run(['codesign','--verify','--deep','--strict',app],check=True)
            if private:
                private.check_tree(app)
            for arch in ['arm64','x86_64']:
                subprocess.run(['lipo','-verify_arch',arch,binary],check=True)
            v = subprocess.check_output([binary,'--version'],text=True).strip()
            if v != 'KienzleDoku Connect ' + VERSION:
                raise RuntimeError('Abweichende Programmversion')
        app.rename(destination)
    print(destination)

if __name__ == '__main__':
    parser = argparse.ArgumentParser()
    parser.add_argument('output',type=Path)
    parser.add_argument('--product-key-file', type=Path)
    args = parser.parse_args()
    build(args.output.resolve(), args.product_key_file)
