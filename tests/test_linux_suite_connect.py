"""Integration with the actual Connect command parser and synthetic TOML."""

import contextlib
import io
import json
import os
from pathlib import Path
import tempfile
import tomllib
import unittest
from unittest.mock import patch
from installer import linux_system as admin
from installer.linux_plan import plan


@unittest.skipUnless(os.environ.get("KD_TEST_CONNECT20"), "Requires isolated Connect test program")
class ConnectIntegration(unittest.TestCase):
    def setUp(self):
        stack = contextlib.ExitStack()
        self.addCleanup(stack.close)
        root = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.file = root / "config.toml"
        stack.enter_context(patch.dict(os.environ, KD_TEST_SYSTEM_FILE=str(self.file)))
        stack.enter_context(patch.object(admin, "CONNECT", Path(os.environ["KD_TEST_CONNECT20"])))
        stack.enter_context(contextlib.redirect_stdout(io.StringIO()))

    def submit(self, name):
        cfg = json.loads(
            (Path(__file__).resolve().parents[1] / "examples" / (name + ".json")).read_bytes()
        )
        p = plan(cfg)
        admin.update_roles(p["roles"], p["t2med"])
        before = self.file.read_bytes()
        admin.update_roles(p["roles"], p["t2med"])
        self.assertEqual(self.file.read_bytes(), before)
        return tomllib.loads(self.file.read_text())

    def test_server_then_workstation(self):
        config = self.submit("praxisserver")
        self.assertEqual(config["ocr"]["service"]["account"], "kienzledoku-ocr")
        self.assertTrue(config["sumup"]["service"]["enabled"])
        config = self.submit("empfang")
        self.assertTrue(config["sumup"]["service"]["enabled"])
        self.assertTrue(config["sumup"]["workstation"]["enabled"])
        self.assertTrue(config["datenpflege"]["service"]["enabled"])
        self.assertTrue(config["datenpflege"]["workstation"]["enabled"])
        self.assertFalse(config["datenpflege"].get("settings", {}).get("devices"))
        self.assertEqual(config["sms"]["adapter"], "/opt/kienzledoku-sms/kienzledoku-sms")
        self.assertFalse(config["record"]["enabled"])

    def test_combined_and_disable(self):
        cfg = self.submit("kombiniert")
        self.assertTrue(cfg["befundwand"]["service"]["enabled"])
        self.assertEqual(cfg["ocr"]["workstation"]["url"], "https://10.1.1.3:8443")
        p = plan(dict(intent="disable", workstation={"ocr": {}}))
        admin.update_roles(p["roles"])
        admin.connect(["--check-role", "ocr", "service"])
        with self.assertRaises(ValueError):
            admin.connect(["--check-role", "ocr", "workstation"])

    def test_disable_then_remove_keeps_service(self):
        self.submit("praxisserver")
        before = self.submit("empfang")
        ws = {name: {} for name in ("sms", "datenpflege", "sumup")}
        admin.update_roles(plan(dict(intent="disable", workstation=ws))["roles"])
        disabled = tomllib.loads(self.file.read_text())
        self.assertEqual(disabled["sms"]["adapter"], before["sms"]["adapter"])
        self.assertEqual(disabled["datenpflege"].get("settings"), before["datenpflege"].get("settings"))
        admin.update_roles(plan(dict(intent="remove", workstation=ws))["roles"])
        removed = tomllib.loads(self.file.read_text())
        self.assertFalse(removed["sms"]["adapter"])
        for name in ("datenpflege", "sumup"):
            self.assertEqual(removed[name]["service"], before[name]["service"])
            self.assertFalse(removed[name]["workstation"]["url"])
        self.assertFalse(removed["datenpflege"].get("settings", {}).get("devices"))
        self.assertEqual(removed["t2med"], before["t2med"])

    def test_service_removal_maintains_workstation(self):
        before = self.submit("kombiniert")
        admin.update_roles(plan(dict(intent="remove", server={"ocr": {}}))["roles"])
        after = tomllib.loads(self.file.read_text())
        self.assertEqual(after["ocr"]["workstation"], before["ocr"]["workstation"])
        self.assertFalse(after["ocr"]["service"]["enabled"])
        self.assertFalse(after["ocr"]["service"].get("account"))

    def test_t2med_stale_write_blocked(self):
        self.submit("befundwand")
        req = {"changes": [{"module": "record", "role": "workstation", "enabled": True}]}
        r = admin.connect(["--suite-plan"], req)
        text = self.file.read_text() + "\n# external\n"
        self.file.write_text(text)
        with self.assertRaises(ValueError):
            admin.connect(["--suite-apply"], dict(req, revision=r["revision"]))
        self.assertEqual(text, self.file.read_text())
