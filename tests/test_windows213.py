"""Synthetic Windows recovery and Datenpflege contracts. Never touch the installed suite."""
import json
from pathlib import Path
import tempfile
from unittest import TestCase
from unittest.mock import patch
import zipfile

from installer import windows_diagnostics as diag, windows_suite as suite


class Windows213(TestCase):
    def setUp(self):
        self.hw=dict(info=dict(hardware=dict(Build=26100)), lan_addresses=['10.0.83.140'])
        self.cfg=suite.additional({},self.hw)
        self.cfg.update(mode='server',commander=False,services=['datenpflege'],listen_host='10.0.83.140',
                        t2med_url='https://praxis:16567/aps/fhir/api/r4')
        self.cfg['module_urls']['datenpflege']='https://server'

    def test_server_address_and_allowed_networks(self):
        data=suite.prepare(self.cfg,self.hw)
        self.assertEqual(data['ports'],[8444])
        self.assertEqual(data['modules']['server']['datenpflege']['allowedNetworks'],'')
        self.cfg['module_urls']['datenpflege']='https://server:9444'
        self.cfg['module_settings']=json.dumps({'server':{'datenpflege':dict(allowedNetworks='10.0.83.42,10.0.83.43/32',workstations=['legacy'])}})
        data=suite.prepare(self.cfg,self.hw)
        self.assertEqual(data['ports'],[9444])
        self.assertEqual(data['modules']['server']['datenpflege'],dict(listenAddress='10.0.83.140',
            publicUrl='https://server:9444',allowedNetworks='10.0.83.42/32,10.0.83.43/32'))
        for url in ('https://server:8185','https://server:8446','https://server:18765','http://server'):
            self.cfg['module_urls']['datenpflege']=url
            with self.assertRaises(ValueError):suite.prepare(self.cfg,self.hw)
        with self.assertRaises(ValueError):suite.administration_ips('0.0.0.0/0')

    def test_port_change_checks_new_binding(self):
        old={'Commander':False,'Services':{'datenpflege':{'publicUrl':'https://server:9444'}}}
        self.hw['info'].update(previous=old,listeners=[dict(LocalPort=9444,LocalAddress='::'),dict(LocalPort=9544,LocalAddress='0.0.0.0')])
        self.cfg['role_actions']['services']['datenpflege']='keep'
        self.cfg['module_urls']['datenpflege']='https://server:9444'
        self.assertEqual(suite.prepare(self.cfg,self.hw)['ports'],[9444])
        self.cfg['module_urls']['datenpflege']='https://server:9544'
        with self.assertRaisesRegex(ValueError,'9544'):suite.prepare(self.cfg,self.hw)
        self.assertEqual(suite.administration_ips('10.0.83.42/24'),'10.0.83.0/24')

    def test_workstation_no_device_secret(self):
        self.cfg.update(mode='client',services=[],workstations=['datenpflege'],record=False,
                        module_settings=json.dumps({'workstation':{'datenpflege':dict(
                        devices=['legacy'],workstation='legacy',default_tablet='legacy',ca_file='C:\\ca.pem')}}))
        data=suite.prepare(self.cfg,self.hw)
        self.assertEqual(data['module_options']['workstation']['datenpflege'],dict(ca_file='C:\\ca.pem'))
        self.assertFalse(data['module_secrets'])
        self.assertNotIn('legacy',json.dumps(data['module_options']))

    def test_zip_cancel(self):
        with patch.object(diag,'shell',return_value='') as shell:
            self.assertEqual(diag.save('fake','2.1.3',{},None,'localhost',[]),dict(cancelled=True))
            self.assertEqual(shell.call_count,1)
            self.assertIn('OverwritePrompt=$true',shell.call_args.args[1])

    def test_zip_whitelist(self):
        with tempfile.TemporaryDirectory() as tmp:
            root=Path(tmp)
            (root/'Logs').mkdir()
            (root/'Logs'/'installation.log').write_text('[2026-01-02 03:04:05] ConnectFailure SECRET\n')
            (root/'Logs'/'commander-LAN.json').write_text(json.dumps(dict(Attempts=4,Listener=True,
                Result='failed',Code='SECRET HTTP 401',Body='SECRET')))
            target=root/'Diagnose mit Umlaut ä.zip'
            state=dict(stage='network',completed=['service','SECRET'],error='SECRET HTTP 401',logs=['SECRET'])
            with patch.object(diag,'shell',side_effect=[str(target),json.dumps(dict(Listen=[8185,9999],Rule='SECRET',other='SECRET'))]):
                self.assertEqual(diag.save('fake','2.1.3',state,root,'10.0.83.42',[8185]),dict(path=str(target)))
            with zipfile.ZipFile(target) as file:
                self.assertNotIn(b'SECRET',b''.join(file.read(x) for x in file.namelist()))
                self.assertEqual(json.loads(file.read('Netzwerk.json'))['Aktive Ports'],[8185])
                self.assertEqual(json.loads(file.read('Commander-LAN.json'))['Versuche'],4)
                self.assertEqual(json.loads(file.read('Setup.json'))['Fehlercode'],'HTTP 401')
