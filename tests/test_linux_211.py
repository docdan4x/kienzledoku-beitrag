"""Integration with the private Befundwand web service. No live systemd calls."""

import contextlib
import io
import unittest
from unittest.mock import patch

from installer import linux_overview, linux_system
from installer.linux_plan import plan, preflight_ports


class Befundwand164(unittest.TestCase):
    def test_only_own_ports(self):
        opts = dict(publicUrl="https://10.1.1.3:8445", bindAddress="10.1.1.3",
                    allowedNetworks="10.1.1.0/24")
        p = plan(dict(server={"befundwand": opts}))
        self.assertEqual({(s["bind"], s["port"]) for s in p["listeners"]},
                         {("10.1.1.3", 8445), ("127.0.0.1", 18765)})
        busy = [dict(name="nginx", bind="0.0.0.0", port=port) for port in (80, 443)]
        preflight_ports(p, {}, busy)
        for port in (8445, 18765):
            with self.assertRaisesRegex(ValueError, str(port)):
                preflight_ports(p, {}, busy + [dict(name="other", bind="0.0.0.0", port=port)])

    def test_service_health_includes_private_apache(self):
        p = dict(intent="install", components=[dict(name="befundwand", role="server")])
        with patch.object(linux_overview, "output", side_effect=["active", "inactive"]) as probe:
            with contextlib.redirect_stdout(io.StringIO()):
                result = linux_overview.report(p, "test", {})
            self.assertIn("Dienst prüfen", result)
            self.assertEqual([call.args[0][-1] for call in probe.call_args_list],
                             ["kienzledoku-befundwand", "kienzledoku-befundwand-apache"])

    def test_upgrade_and_reconfiguration(self):
        for role in ("server", "workstation"):
            entry = dict(schema=1, id="befundwand", role=role, version="1.6.4")
            task = dict(key="befundwand." + role, settings={})
            for installed, expected in (("1.6.3", "update"), ("1.6.4", "configure")):
                info = dict(status="present", managed=True, installedVersion=installed)
                with patch.object(linux_system, "invoke", side_effect=[info, dict(status="unchanged")]) as run:
                    with patch.object(linux_system, "show_changes"):
                        linux_system.run_adapter(None, entry, task, "install", None)
                self.assertEqual(run.call_args.args[2]["intent"], expected)
