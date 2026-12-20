"""Operator workflow on synthetic LANs. No system installation and no external destinations."""

import contextlib
import hashlib
import io
import json
import os
from pathlib import Path
import pty
import select
import ssl
import subprocess
import sys
import tempfile
import threading
import time
import tomllib
import unittest
from http.server import BaseHTTPRequestHandler, ThreadingHTTPServer
from unittest.mock import patch, Mock

from installer import linux_certificates as cert, linux_dialog as dialog, linux_network as net
from installer import linux_profiles as profiles, linux_terminal as ui, linux_wizard as wizard
from installer import linux_suite as suite, linux_system as system
from installer.linux_plan import url

ROOT = Path(__file__).resolve().parents[1]
LAN = dict(ip="10.0.83.140", network="10.0.83.0/24", interface="enp39s0", default=True)


class Network(unittest.TestCase):
    def interface(self, dev, ip, bits=24):
        return dict(
            ifname=dev,
            flags=["UP"],
            addr_info=[dict(family="inet", scope="global", local=ip, prefixlen=bits)],
        )

    def test_route_priority_docker_and_vpn(self):
        addresses = [
            self.interface("wg1", "10.37.72.2", 32),
            self.interface("docker0", "172.17.0.1", 16),
            self.interface("enp2", "10.1.3.4", 23),
            self.interface("enp39s0", LAN["ip"]),
        ]
        result = net.candidates(
            addresses,
            [dict(dev="enp2", metric=700), dict(dev="enp39s0", prefsrc=LAN["ip"], metric=100)],
        )
        self.assertEqual(result[0], LAN)
        self.assertEqual(len(result), 2)
        self.assertEqual(result[1]["network"], "10.1.2.0/23")
        self.assertFalse(result[1]["default"])

    def test_manual_fallback(self):
        with patch.object(net.os, "access", return_value=False):
            self.assertEqual(net.detect(), [])
        with (
            patch.object(net.os, "access", return_value=True),
            patch.object(net.subprocess, "check_output", side_effect=OSError),
        ):
            self.assertEqual(net.detect(), [])
        with patch("builtins.input", side_effect=["bad", "10.1.2.3"]):
            self.assertEqual(wizard.network_selection([]), ("10.1.2.3", ""))

    def test_address_rules(self):
        self.assertEqual(net.t2med_url("10.1.2.3"), "https://10.1.2.3:16567/aps/fhir/api/r4")
        self.assertEqual(
            net.t2med_url("https://praxis:17010/aps/fhir/api/r4/"),
            "https://praxis:17010/aps/fhir/api/r4",
        )
        self.assertEqual(net.networks("10.0.83.1/24,10.0.83.0/24"), LAN["network"])
        for bad in ("", "0.0.0.0/0", "192.168.3.1/70", "1.1.1.0/24"):
            with self.assertRaises(ValueError):
                net.networks(bad)
        for bad in (
            "https://user:pass@praxis",
            "999.1.1.1",
            "http://praxis",
            "vpn:100000",
            "host:0",
            "probe?t=abc",
        ):
            with self.assertRaises(ValueError):
                net.t2med_url(bad)

    def test_multi_selection(self):
        other = dict(ip="10.1.2.3", network="10.1.2.0/25", interface="lan1", default=False)
        with patch("builtins.input", side_effect=["2", ""]):
            self.assertEqual(wizard.network_selection([LAN, other]), ("10.1.2.3", "10.1.2.0/25"))


class Dialog(unittest.TestCase):
    def setUp(self):
        self.out = io.StringIO()
        self.enterContext(contextlib.redirect_stdout(self.out))
        self.temp = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.enterContext(patch.object(net, "detect", return_value=[LAN]))
        self.enterContext(patch.object(wizard, "CONFIG", self.temp / "config.toml"))
        self.enterContext(patch.object(wizard, "active_ports", return_value=[]))
        self.enterContext(patch.object(profiles, "state", return_value=self.temp))
        self.enterContext(patch.object(suite, "CONFIG", self.temp / "config.toml"))
        self.legacy = Mock()
        self.legacy.client_config.config_path.return_value = self.temp / "missing"

    def test_0_and_z(self):
        for op in (
            lambda: ui.choose("x", {"yes": "j"}),
            lambda: ui.choose("x", {"yes": "j"}, multiple=True),
            lambda: ui.yes("ok"),
            lambda: dialog.select({}),
        ):
            with patch("builtins.input", return_value="0"), self.assertRaises(ui.Cancel):
                op()
        with patch("builtins.input", side_effect=["?", "z"]), self.assertRaises(ui.Back):
            ui.choose("x", dict(first="a"))
        self.assertEqual(ui.clean("abc\x08d\x7fe"), "abe")

    def test_explicit_and_default_choices(self):
        with patch("builtins.input", side_effect=["1", "1", "", "n"]):
            req = dialog.select({})
        self.assertEqual(set(req["server"]), set(dialog.ACCOUNTS))
        with patch("builtins.input", side_effect=["1", "2", ""]):
            req = dialog.select({})
        self.assertEqual(req["server"], {"commander": {}})

    def test_practice_walkthrough(self):
        req = dict(
            intent="install", server={n: {} for n in ("ocr", "befundwand", "sumup", "datenpflege")}
        )
        flow = wizard.Wizard(req, {}, self.legacy, None)
        answers = [
            "",
            "",
            "",
            "10.37.54.120",
            "",
            "Praxis",
            "Weg 1",
            "12345 Test",
            "2",
            "",
            "",
            "1",
            "H1",
            "T1",
            "",
            "1",
            "j",
            "",
        ]
        with (
            patch("builtins.input", side_effect=answers),
            patch.object(cert, "preview", return_value=fixture()),
        ):
            result = flow.review(suite.describe, suite.prepare_connection)
        self.assertEqual(result["t2med"]["cdn_port"], 16570)
        self.assertEqual(req["server"]["befundwand"]["allowedNetworks"], LAN["network"])
        self.assertEqual(req["server"]["sumup"]["sumup"]["reader_id"], "T1")
        self.assertEqual(len(flow.pins), 2)
        self.assertNotIn("workstations", req["server"]["datenpflege"])
        self.assertEqual(req["server"]["datenpflege"]["allowedNetworks"], "")
        self.assertIn("jeder Rechner mit Zugriff auf Datenpflege", self.out.getvalue())
        for name, options in req["server"].items():
            self.assertEqual(options["publicUrl"], url(LAN["ip"], name))
        self.assertIn("Wir richten jetzt SumUp ein.", self.out.getvalue())

    def test_ip_restriction_only_after_opt_in(self):
        opts = {"publicUrl": "https://10.1.1.3:8444"}
        flow = wizard.Wizard({"server": {"datenpflege": opts}}, {}, self.legacy, None)
        with patch("builtins.input", side_effect=[""]) as answer:
            flow.server("datenpflege", opts, False)
        self.assertEqual(answer.call_count, 1)
        self.assertEqual(opts["allowedNetworks"], "")
        flow.advanced = True
        with patch("builtins.input", side_effect=["", "", "j", "", "10.1.1.5,10.1.2.0/24"]):
            flow.server("datenpflege", opts, False)
        self.assertEqual(opts["allowedNetworks"], "10.1.1.5/32,10.1.2.0/24")

    def test_disable_existing_management_restriction(self):
        for previous in ("127.0.0.1/32", "10.1.1.5/32"):
            inv = {"datenpflege.server": {"publicUrl": "https://10.1.1.3:8444", "allowedNetworks": previous}}
            opts = {}
            flow = wizard.Wizard({"intent": "configure", "server": {"datenpflege": opts}}, inv, self.legacy, None)
            with patch("builtins.input", side_effect=["n", ""]):
                flow.server("datenpflege", opts, False)
                flow.server("datenpflege", opts, False)
            self.assertEqual(opts["allowedNetworks"], "")
            self.assertIn(previous, self.out.getvalue())

    def test_review_edit_and_back(self):
        req = dict(server={"ocr": {}}, intent="install")
        flow = wizard.Wizard(req, {}, self.legacy, None)
        with (
            patch(
                "builtins.input",
                side_effect=[
                    "",
                    "",
                    "z",
                    "",
                    "",
                    "praxis",
                    "",
                    "5",
                    "3",
                    "10.0.83.140:8553",
                    "",
                    "n",
                    "",
                ],
            ),
            patch.object(cert, "preview", return_value=fixture()),
        ):
            result = flow.review(suite.describe, suite.prepare_connection)
        self.assertEqual(result["listeners"][0]["port"], 8553)
        self.assertFalse(req["server"]["ocr"]["writeEnabled"])

    def test_no_t2med_for_commander(self):
        flow = wizard.Wizard({"server": {"commander": {}}}, {}, self.legacy, None)
        self.legacy.server_answers.return_value = ({}, None, None, None, None)
        with (
            patch.object(cert, "preview", side_effect=AssertionError),
            patch.object(wizard, "preflight_ports"),
            patch("builtins.input", return_value=""),
        ):
            result = flow.review(suite.describe, suite.prepare_connection)
        self.assertTrue(result["bench"])
        self.assertFalse(result["connect"])

    def test_portable_and_local_draft(self):
        req = {
            "server": {
                "sumup": {
                    "practice": {"name": "Privat"},
                    "sumup": {"mode": "live", "app_id": "a", "reader_id": "secret-id"},
                    "secretRefs": {"sumup.api_key": "secret-key"},
                    "publicUrl": "https://demo:8446",
                },
                "commander": {"port": 8186},
            },
            "t2med": {
                "target": "https://praxis:16567/aps/fhir/api/r4",
                "certificates": {"secret": "secret-cert"},
                "ca_file": "/secret-path",
            },
        }
        dest = self.temp / "export.json"
        profiles.write_profile(dest, req)
        text = dest.read_text()
        self.assertNotIn("secret", text)
        self.assertNotIn("Privat", text)
        self.assertEqual(profiles.load(dest)["server"]["commander"]["port"], 8186)
        with self.assertRaises(FileExistsError):
            profiles.write_profile(dest, req)
        profiles.save_pending(req, "abc")
        self.assertNotIn("secret-key", profiles.checkpoint().read_text())
        self.assertEqual(profiles.checkpoint().stat().st_mode & 0o777, 0o600)
        self.assertEqual(
            profiles.load(profiles.checkpoint(), True)["server"]["sumup"]["practice"]["name"], "Privat"
        )
        profiles.clear_pending("other")
        self.assertTrue(profiles.checkpoint().exists())
        profiles.clear_pending("abc")
        self.assertFalse(profiles.checkpoint().exists())
        data = json.loads(text)
        data["selection"]["pins"] = [{"module": "cdn"}]
        dest.write_text(json.dumps(data))
        with self.assertRaises(ValueError):
            profiles.load(dest)

    def test_check_pins(self):
        data = fixture()
        with patch("builtins.input", side_effect=["1", "j"]):
            pins = cert.prompt(data)
        self.assertEqual([x["module"] for x in pins], ["t2med", "cdn"])
        data["reports"][0].update(previous="old", sha256="new")
        with patch("builtins.input", side_effect=["1", "n", "j"]):
            pins = cert.prompt(data)
        self.assertEqual([x["module"] for x in pins], ["cdn"])
        self.assertIn("Zertifikat geändert", self.out.getvalue())
        for item in data["reports"]:
            item.update(can_pin=False, allowed=True, previous=item["sha256"])
        with patch("builtins.input", return_value="3"):
            self.assertEqual(cert.prompt(data), [])

    def test_existing_different_port_not_overwritten(self):
        req = {"server": {"ocr": {}}}
        flow = wizard.Wizard(
            req, {"ocr.server": dict(publicUrl="https://existing:9150")}, self.legacy, None
        )
        with patch("builtins.input", side_effect=["", ""]):
            flow.network()
        self.assertEqual(req["server"]["ocr"]["publicUrl"], "https://existing:9150")


def fixture():
    reports = [
        dict(
            module=name,
            address="server:" + str(port),
            subject="test",
            issuer="example",
            not_before="start",
            not_after="end",
            result="test",
            can_pin=True,
            allowed=False,
            sha256="equal",
        )
        for name, port in (("t2med", 16567), ("cdn", 16570))
    ]
    return dict(reports=reports, reviewed=int(time.time()))


class TerminalTests(unittest.TestCase):
    def test_real_pty_backspace_arrow_space_cancel(self):
        import termios

        m, s = pty.openpty()
        self.addCleanup(os.close, m)
        self.addCleanup(os.close, s)
        before = termios.tcgetattr(s)
        prog = """from installer.linux_terminal import *
a=ask('Adresse')
b=choose('Auswahl',dict(a='Eins',b='Zwei'),multiple=True)
c=choose('Einzeln',dict(a='Eins',b='Zwei'))
try: choose('Ende',dict(a='Eins'))
except Cancel: print('PASS',a,b,c)
"""
        child = subprocess.Popen(
            [sys.executable, "-B", "-c", prog], cwd=ROOT, stdin=s, stdout=s, stderr=s
        )
        self.addCleanup(lambda: child.kill() if child.poll() is None else None)
        out = b""

        def wait_for(text):
            nonlocal out
            end = time.monotonic() + 5
            chunk = b""
            while text.encode() not in chunk:
                if not select.select([m], [], [], max(0, end - time.monotonic()))[0]:
                    self.fail(repr(out[-350:]))
                data = os.read(m, 4096)
                out += data
                chunk += data

        for txt, keys in [
            ("Adresse", "10.0.83.1ü\x08x\x7f40\r"),
            ("Leertaste", "\x1b[B \r"),
            ("Einzeln", "\x1b[B\r"),
            ("Ende", "0\r"),
        ]:
            wait_for(txt)
            os.write(m, keys.encode())
        wait_for("PASS")
        self.assertEqual(child.wait(timeout=3), 0)
        self.assertIn(b"PASS 10.0.83.140 ['b'] b", out)
        after = termios.tcgetattr(s)
        # macOS toggles PENDIN internally on return to canonical mode.
        for attrs in (before, after):
            attrs[3] &= ~getattr(termios, "PENDIN", 0)
        self.assertEqual(before, after)


@unittest.skipUnless(os.environ.get("KD_TEST_CONNECT20"), "local Connect test harness required")
class PinIntegration(unittest.TestCase):
    def test_actual_go_wire_two_local_ports(self):
        folder = Path(self.enterContext(tempfile.TemporaryDirectory()))
        self.enterContext(patch.dict(os.environ, KD_TEST_SYSTEM_FILE=str(folder / "settings.toml")))
        binary = Path(os.environ["KD_TEST_CONNECT20"])
        self.enterContext(patch.object(system, "CONNECT", binary))
        subprocess.run(
            [
                "openssl",
                "req",
                "-x509",
                "-newkey",
                "rsa:2048",
                "-nodes",
                "-days",
                "1",
                "-subj",
                "/CN=praxis.invalid",
                "-keyout",
                "key",
                "-out",
                "leaf",
            ],
            cwd=folder,
            check=True,
            capture_output=True,
        )
        ctx = ssl.SSLContext(ssl.PROTOCOL_TLS_SERVER)
        ctx.load_cert_chain(folder / "leaf", folder / "key")

        def serve():
            server = ThreadingHTTPServer(("127.0.0.1", 0), BaseHTTPRequestHandler)
            server.socket = ctx.wrap_socket(server.socket, server_side=True)
            self.addCleanup(server.server_close)
            self.addCleanup(server.shutdown)
            threading.Thread(target=server.serve_forever, daemon=True).start()
            return server.server_port

        target = dict(target=f"https://127.0.0.1:{serve()}/aps/fhir/api/r4", cdn_port=serve())
        reply = cert.preview(binary, target, None)
        self.assertFalse((folder / "settings.toml").exists())
        with patch("builtins.input", side_effect=["1", "j"]), contextlib.redirect_stdout(io.StringIO()):
            pins = cert.prompt(reply)
            system.update_roles([], target, pins)
        conf = tomllib.loads((folder / "settings.toml").read_text())
        self.assertEqual(len(conf["certificates"]), 2)
        rev = hashlib.sha256((folder / "settings.toml").read_bytes()).hexdigest()
        again = cert.preview(binary, {}, rev)
        self.assertTrue(all(i["allowed"] and not i["can_pin"] for i in again["reports"]))


class RestartAfterCommander(unittest.TestCase):
    def test_imports_keep_release_immutable_and_extra_files_are_rejected(self):
        from installer import linux_bootstrap as boot

        with tempfile.TemporaryDirectory() as temp:
            root = Path(temp)
            releases = root / "releases"
            releases.mkdir()
            source = root / "source"
            entries = {}
            for name in ("kienzledoku_linux_runtime.py", "server-windows/linux/managed_update.py"):
                dest = source / name
                dest.parent.mkdir(parents=True, exist_ok=True)
                dest.write_bytes((ROOT / name).read_bytes())
                entries[name] = [boot.digest(dest.read_bytes()), False]
            manifest = json.dumps(entries).encode()
            (source / "files.json").write_bytes(manifest)
            expected = boot.digest(manifest)
            with patch.object(boot, "verify_parent") as guard:
                boot.stage(source, expected, releases)
                target = releases / expected
                subprocess.run(
                    [
                        sys.executable,
                        "-I",
                        "-B",
                        "-c",
                        "import sys;sys.path[:0]=['.','server-windows/linux'];"
                        "import kienzledoku_linux_runtime,managed_update",
                    ],
                    check=True,
                    cwd=target,
                )
                self.assertFalse(list(target.rglob("__pycache__")))
                boot.stage(source, expected, releases)
                guard.assert_called_with(releases)
                rogue = target / "__pycache__"
                rogue.mkdir()
                (rogue / "foreign.pyc").write_bytes(b"unknown")
                with self.assertRaisesRegex(ValueError, "zusätzliche"):
                    boot.stage(source, expected, releases)
