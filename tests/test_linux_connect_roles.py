"""Uses a Go test binary and an isolated system configuration, never the real installer."""
import contextlib
import io
import json
import os
from pathlib import Path
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from installer import linux_cli as cli


@unittest.skipUnless(os.environ.get("KD_TEST_CONNECT20"), "Provide the isolated Connect go test -c binary")
class TestCombinedInstall(unittest.TestCase):
    def test_role_plan(self):
        binary=Path(os.environ["KD_TEST_CONNECT20"]).resolve()
        with tempfile.TemporaryDirectory() as tmp, patch.object(cli, "CENTRAL_CONNECT", binary):
            config=Path(tmp)/"system.toml"
            source=Path(tmp)/"request.json"
            with patch.dict(os.environ,KD_TEST_SYSTEM_FILE=str(config)), contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(subprocess.check_output([binary,"--config-path"],text=True).strip(),str(config))
                subprocess.run([binary,"--init"],check=True,capture_output=True)
                ws=dict(module="ocr",role="workstation",enabled=True,mode="server",url="https://practice.invalid:8444")
                service=dict(module="ocr",role="service",enabled=True)
                source.write_text(json.dumps(dict(changes=[ws,service])))
                before=config.read_bytes()
                cli.connect_roles(source,True)
                with patch.object(cli,"yes",return_value=False):
                    cli.connect_roles(source,False)
                self.assertEqual(before,config.read_bytes())
                with patch.object(cli,"yes",return_value=True):
                    cli.connect_roles(source,False)
                    source.write_text(json.dumps(dict(changes=[dict(service,enabled=False)])))
                    cli.connect_roles(source,False)
                self.assertEqual(subprocess.run([binary,"--check-role","ocr","workstation"]).returncode,0)
                self.assertNotEqual(subprocess.run([binary,"--check-role","ocr","service"],capture_output=True).returncode,0)
                def stale(*_):
                    config.write_text(config.read_text()+"# concurrent edit\n")
                    return True
                source.write_text(json.dumps(dict(changes=[service])))
                with patch.object(cli,"yes",side_effect=stale), self.assertRaises(ValueError):
                    cli.connect_roles(source,False)
                self.assertTrue(config.read_text().endswith("# concurrent edit\n"))


if __name__=="__main__":
    unittest.main()
