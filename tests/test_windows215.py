"""Windows 2.1.5. Local plan, update and redacted diagnostic contracts."""
from pathlib import Path
import io
import json
import tempfile
from unittest import TestCase
from zipfile import ZipFile

from installer import windows_diagnostics as diag, windows_suite as suite


class Windows215(TestCase):
    def config(self, previous=None):
        old = {}
        if previous is not None:
            old = {'Services': {'datenpflege': {'publicUrl': 'https://dp:9544', 'allowedNetworks': previous}}}
            old['Commander'] = False
        hw = dict(info=dict(hardware=dict(Build=26100), previous=old), lan_addresses=['192.168.3.8'])
        cfg = suite.additional(old, hw)
        cfg.update(mode='server', commander=False, services=['datenpflege'], listen_host='192.168.3.8',
                   t2med_url='https://praxis:16567/aps/fhir/api/r4')
        if not old:
            cfg['module_urls']['datenpflege'] = 'https://dp:8444'
        return cfg, hw

    def test_new_and_existing_unrestricted(self):
        for previous in (None, ''):
            cfg, hw = self.config(previous)
            request = suite.prepare(cfg, hw)
            self.assertEqual(request['modules']['server']['datenpflege']['allowedNetworks'], '')
            self.assertIn('ohne PIN praxisweit', ' '.join(suite.summary(cfg, hw)))

    def test_existing_restriction_omitted_or_explicitly_removed(self):
        for old in ('127.0.0.1/32', '192.168.3.0/24', '10.1.2.3/32,10.1.2.4/32'):
            cfg, hw = self.config(old)
            self.assertEqual(json.loads(cfg['module_settings'])['server']['datenpflege']['allowedNetworks'], old)
            for value, expected in (({}, old), ({'allowedNetworks': ''}, '')):
                cfg['module_settings'] = json.dumps({'server': {'datenpflege': value}})
                result = suite.prepare(cfg,hw)
                self.assertEqual(result['ports'], [9544])
                self.assertEqual(result['modules']['server']['datenpflege']['allowedNetworks'], expected)
                self.assertEqual(result['module_options']['server']['datenpflege']['allowedNetworks'], expected)
                self.assertEqual('Keine IP-Beschränkung' in ' '.join(suite.summary(cfg,hw)), expected == '')

    def test_correct_networks_before_confirmation(self):
        cfg, hw = self.config()
        cfg['module_settings'] = json.dumps({'server': {'datenpflege': {
            'allowedNetworks': '192.168.3.92/24, 10.0.83.140/21,192.168.3.0/24, 172.16.0.9'}}})
        result = suite.prepare(cfg, hw)
        corrected = '192.168.3.0/24,10.0.80.0/21,172.16.0.9/32'
        self.assertEqual(result['modules']['server']['datenpflege']['allowedNetworks'], corrected)
        self.assertIn(corrected, ' '.join(suite.summary(cfg,hw)))

    def test_malformed_is_not_unrestricted(self):
        for bad in (None, False, [], ' ', ',', '10.0.1.2,', '192.168.0.2/12','10.0.0.2/0',
                    '192.168.256.4/24', '10.0.0.1/40', '8.8.8.8', '::1/128'):
            with self.subTest(value=bad), self.assertRaises(ValueError):
                suite.administration_ips(bad)

    def test_lan_error_code_and_repair_are_safe(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            (root/'Logs').mkdir()
            (root/'Logs/commander-LAN.json').write_text(json.dumps(dict(Attempts=4, Listener=False,
                Http=False, Repair='rebuilt', FirstCode='ConnectionRefused', Code='TimedOut',
                Body='SECRET', Result='failed')))
            status = dict(stage='network', phase='ready', completed=['service'], error='TimedOut SECRET')
            with ZipFile(io.BytesIO(diag.archive('2.1.5',root,status,{},[]))) as z:
                self.assertNotIn(b'SECRET',b''.join(z.read(f) for f in z.namelist()))
                info = json.loads(z.read('Setup.json'))
                self.assertEqual((info['Phase'], info['Fehlercode']), ('network','TimedOut'))
                lan = json.loads(z.read('Commander-LAN.json'))
                self.assertEqual((lan['Erster Fehler'], lan['Reparatur']), ('ConnectionRefused','rebuilt'))

