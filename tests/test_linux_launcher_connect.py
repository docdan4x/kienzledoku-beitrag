"""Exercise the installed Linux URL handler with a disposable Connect executable."""
from pathlib import Path
import os
import shlex
import shutil
import subprocess
import tempfile
import unittest


TEMPLATE = Path(__file__).resolve().parents[1] / 'linux/kienzledoku-launcher.sh'


@unittest.skipUnless(shutil.which('bash'), 'Bash required for Linux desktop launcher')
class LinuxLauncherConnectTest(unittest.TestCase):
    def test_record_and_ocr_reach_connect_on_stdin(self):
        with tempfile.TemporaryDirectory(prefix="connect launcher ") as directory:
            root = Path(directory)
            stub = root / 'kienzleconnect'
            stub.write_text('#!/bin/sh\n[ "$#" = 1 ] && [ "$1" = --deep-link-stdin ] || exit 2\n'
                            'cat >> "$CAPTURE"\n')
            stub.chmod(0o700)
            capture = root / 'capture'
            log = root / 'launcher.log'
            launcher = root / 'launcher.sh'
            central = root / 'central'
            script = TEMPLATE.read_text().replace('connect=/usr/local/bin/kienzleconnect', 'connect='+shlex.quote(str(central)))
            for token, value in {'@PYTHON3@': '/unused', '@DATA_DIR@': root, '@LOG_PATH@': log}.items():
                script = script.replace(token, shlex.quote(str(value)))
            launcher.write_text(script)
            for module in ('record', 'ocr', 'sumup', 'befundwand', 'datenpflege'):
                if module=='ocr':
                    stub.rename(central)
                with self.subTest(module=module):
                    capture.write_bytes(b'')
                    url = f'kienzledoku://?aktion={module}&kontextId=test&fhirBasisUrl=https%3A%2F%2Ftest.invalid&oAuthToken=test%2Bonly'
                    subprocess.run(['bash', str(launcher), url], check=True,
                                   env={**os.environ, 'CAPTURE': str(capture)})
                    self.assertEqual(capture.read_bytes(), url.encode())
                    self.assertNotIn('oAuthToken', log.read_text())
