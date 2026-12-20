"""Full local adapter conversation with simulated root, Connect and systemd."""

from contextlib import ExitStack, redirect_stdout
from pathlib import Path
import io
import json
import subprocess
import tempfile
import unittest
from unittest.mock import patch
from installer import linux_system as system, linux_plan as logic, linux_desktop as desktop
from installer.linux_package import PackageError


class Integration(unittest.TestCase):
    def setUp(self):
        stack = ExitStack()
        self.addCleanup(stack.close)
        self.root = Path(stack.enter_context(tempfile.TemporaryDirectory()))
        self.cfg = self.root / "etc/kienzledoku.toml"
        self.state = self.root / "state"
        self.state.mkdir()
        (self.root / "kienzleconnect").write_bytes(b"fake-test")
        for k, v in dict(
            ROOT=self.root,
            STATE=self.state,
            INVENTORY=self.state / "inventory.json",
            CONFIG=self.cfg,
            CONNECT=self.root / "bin/kienzleconnect",
            LAUNCH=self.root / "bin/manager",
        ).items():
            stack.enter_context(patch.object(system, k, v))
        stack.enter_context(
            patch.object(
                system, "ensure_folder", side_effect=lambda d, *x: d.mkdir(parents=True, exist_ok=True)
            )
        )
        stack.enter_context(patch.object(system, "connect", side_effect=self.connect))
        stack.enter_context(patch.object(system, "tty_confirm", return_value=True))
        stack.enter_context(patch.object(system, "module_folder", return_value=self.root))
        stack.enter_context(patch.object(system, "invoke", side_effect=self.invoke))
        self.done = []
        self.events = []
        self.tx = system.Transaction("kd" + "c" * 24)
        self.inventory = {}
        self.catalog = {
            k: dict(id=k.split(".")[0], role=k.split(".")[1], version=v, schema=1)
            for k, v in logic.BUNDLES.items()
        }
        self.fail = None

    def connect(self, args, request=None):
        self.events.append(args[0])
        if args[0] == "--version":
            return "KienzleDoku Connect 2.2.0"
        if args[0] == "--suite-plan":
            return dict(revision="a" * 64, changes=[v["module"] for v in request["changes"]] or ["init"])
        if args[0] == "--suite-apply":
            self.assertEqual(request["revision"], "a" * 64)
            self.cfg.write_text(json.dumps(request))
        if args[0] == "--check":
            self.assertTrue(self.cfg.exists())

    def invoke(self, folder, action, request):
        name = request["id"]
        self.events.append((name, action))
        if action == "detect":
            return dict(status="absent")
        if action == "plan":
            return dict(status="ready", changes=["file"], revision="b" * 64)
        if action == "apply":
            self.assertEqual(request["revision"], "b" * 64)
            self.assertTrue(self.cfg.exists())
            self.done.append(name)
        if action == "check" and name == self.fail:
            raise PackageError("Simulierter Dienstfehler")
        if action == "rollback":
            self.assertEqual(self.done.pop(), name)
            self.assertNotIn("settings", request)
        return dict(status="ok", changed=action in ("apply", "rollback"))

    def run_example(self, name):
        cfg = json.loads(
            (Path(__file__).resolve().parents[1] / "examples" / (name + ".json")).read_bytes()
        )
        with redirect_stdout(io.StringIO()):
            system.perform(logic.plan(cfg), self.tx, self.inventory, self.catalog)

    def test_server_sequence_reverse_rollback_and_inventory(self):
        self.run_example("praxisserver")
        self.assertEqual(self.done, ["ocr", "befundwand", "datenpflege", "sumup"])
        self.assertLess(self.events.index("--suite-apply"), self.events.index(("ocr", "detect")))
        self.assertEqual(system.read_inventory()["sumup.server"]["port"], 8446)
        self.assertEqual(system.read_inventory()["befundwand.server"]["listenPort"], 18765)
        self.tx.rollback(self.root, self.catalog)
        self.assertEqual(self.done, [])
        self.assertFalse(self.cfg.exists())
        self.assertFalse(system.CONNECT.exists())
        self.assertFalse(system.LAUNCH.exists())

    def test_datenpflege_clear_previous_access_rule(self):
        self.inventory["datenpflege.server"] = dict(
            publicUrl="https://10.1.1.3:8444", allowedNetworks="127.0.0.1/32"
        )
        req = {"intent": "configure", "server": {"datenpflege": {"allowedNetworks": ""}}}
        p = logic.plan(req, self.inventory)
        self.assertEqual(p["actions"][0]["settings"]["allowedNetworks"], "")
        self.assertTrue(any("ohne PIN" in text for text in p["warnings"]))
        with redirect_stdout(io.StringIO()):
            system.perform(p, self.tx, self.inventory, self.catalog)
        saved = system.read_inventory()
        self.assertNotIn("allowedNetworks", saved["datenpflege.server"])
        later = logic.plan({"intent": "update", "server": {"datenpflege": {}}}, saved)
        self.assertEqual(later["actions"][0]["settings"]["allowedNetworks"], "")

    def test_mid_sequence_failure_restores_old_configuration(self):
        self.cfg.parent.mkdir()
        self.cfg.write_text("saved-config")
        self.fail = "datenpflege"
        with self.assertRaises(PackageError):
            self.run_example("praxisserver")
        self.tx.rollback(self.root, self.catalog)
        self.assertEqual(self.cfg.read_text(), "saved-config")
        self.assertEqual(self.done, [])
        self.assertNotIn(("sumup", "detect"), self.events)

    def test_no_application_for_remote(self):
        self.run_example("befundwand")
        self.assertEqual(self.done, [])
        self.assertNotIn("record", self.cfg.read_text())
        self.assertNotIn("commander", self.cfg.read_text())

    def test_commander_never_initializes_connect(self):
        p = logic.plan({"server": {"commander": {}}})
        system.perform(p, self.tx, self.inventory, self.catalog)
        self.assertFalse(self.cfg.exists())
        self.assertFalse(self.events)

    def test_loopback_wildcard_conflict(self):
        live = logic.live_listeners("header\n 0: 0100007F:20FB 00000000:0000 0A 0")
        self.assertEqual(live[0]["bind"], "127.0.0.1")
        p = logic.plan({"server": {"ocr": {"publicUrl": "https://abc.invalid:8443"}}})
        with self.assertRaisesRegex(ValueError, "8443"):
            logic.preflight_ports(p, {}, live)
        p["listeners"][0]["bind"] = "10.23.1.1"
        logic.preflight_ports(p, {}, live)

    def test_new_client_failure_restores_record(self):
        tid = self.tx.id
        with patch.object(desktop, "data_home", return_value=self.root):
            backup = self.root / (".kienzledoku-suite-" + tid)
            data = self.root / "kienzledoku"
            data.mkdir()
            (data / "kienzledoku.py").write_text("2.0")
            (backup / "previous").mkdir(parents=True)
            (backup / "previous/kienzledoku.py").write_text("1.9.2")
            (backup / "transaction.json").write_text(json.dumps({"schema": 1, "target": str(data)}))
            desktop.revert_record(tid)
            self.assertEqual((data / "kienzledoku.py").read_text(), "1.9.2")

    def test_manager_protocol_input_and_settings(self):
        system.activate(self.tx)
        launcher = system.LAUNCH
        mock = self.root / "fake"
        mock.write_text('#!/bin/sh\n[ "$#" = 1 ] || exit 5\necho "$1"\ncat\n')
        mock.chmod(0o700)
        launcher.write_text(launcher.read_text().replace("/usr/local/bin/kienzleconnect", str(mock)))
        uri = "kienzledoku://record?aktion=befundwand&kontextId=synthetisch"
        self.assertEqual(
            subprocess.check_output([launcher, "--open", uri], input=b"").decode(),
            "--deep-link-stdin\n" + uri,
        )
        self.assertEqual(subprocess.check_output([launcher, "--open"], input=b""), b"--settings\n")
        self.assertNotEqual(subprocess.run([launcher, "--open", "file:///tmp/nope"]).returncode, 0)

    def test_reference_platforms(self):
        import kienzledoku_linux_runtime as runtime

        for rel in ("24.04", "26.04"):
            self.assertEqual(runtime.ubuntu_version("ID=ubuntu\nVERSION_ID=" + rel, "x86_64"), rel)
        with self.assertRaises(ValueError):
            runtime.ubuntu_version("ID=ubuntu\nVERSION_ID=24.04", "aarch64")
