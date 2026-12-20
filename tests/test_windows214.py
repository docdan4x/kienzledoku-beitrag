"""Verify the saved support archive, including the status combination seen on Windows."""
import io
import json
from unittest import TestCase
from zipfile import ZipFile

from installer import windows_diagnostics as diag


class WindowsFirewall214(TestCase):
    def archive(self, rows, error='', done=False):
        status=dict(stage='firewall',phase='ready',completed=['windows','service'],done=done,
                    firewall_checks=rows,error=error)
        with ZipFile(io.BytesIO(diag.archive('2.1.4',None,status,{},[]))) as z:
            return {k:json.loads(z.read(k)) for k in z.namelist()}

    def test_exact_host_status_recorded_without_hiding_hyperv_error(self):
        rows=[dict(layer='Windows',port=8443,result='active',states=['ProfileInactive','Enforced']),
              dict(layer='Hyper-V',port=8443,result='unconfirmed',states=['NoApplicablePorts'])]
        out=self.archive(rows,"Firewall für TCP 8443 – Get-NetFirewallHyperVRule (ActiveStore) meldet den Status 'NoApplicablePorts'.")
        self.assertEqual(out['Setup.json']['Fehlercode'],'Hyper-V TCP 8443 / NoApplicablePorts')
        self.assertEqual(out['Setup.json']['Phase'],'firewall')
        self.assertEqual(out['Firewall.json'][1]['Status'],['ProfileInactive','Enforced'])
        self.assertEqual(out['Firewall.json'][0]['Abfrage'],'Get-NetFirewallHyperVRule')

    def test_technical_whitelist(self):
        rows=[dict(layer='Windows',port=9544,result='unconfirmed',states=['Enforced','LocalFirewallRulesDisallowed','SECRET'],
                   location='SECRET',body='SECRET'),None,dict(layer='SECRET',port=8445,result='active',states=['SECRET'])]
        out=self.archive(rows,'Systemeinrichtung, Zeile 112 • Status SECRET')
        self.assertNotIn('SECRET',json.dumps(out))
        self.assertEqual(out['Setup.json']['Fehlercode'],'Windows TCP 9544 / Enforced, LocalFirewallRulesDisallowed, Unknown')
        self.assertEqual(len(out['Firewall.json']),1)

    def test_before_active_store(self):
        report=self.archive([None],'Firewall für TCP 8443, 8444 – Lesezugriff verweigert SECRET')
        self.assertNotIn('SECRET',json.dumps(report))
        self.assertEqual(report['Setup.json']['Firewall-Ports'],'8443, 8444')

    def test_all_ports_success(self):
        rows=[dict(layer=layer,port=p,result='active',states=states) for p in (8443,8444,8445,8446)
              for layer,states in [('Hyper-V',['OK']),('Windows',['ProfileInactive','Enforced'])]]
        out=self.archive(rows,done=True)
        self.assertEqual(out['Setup.json']['Fehlercode'],'')
        self.assertEqual(len(out['Firewall.json']),8)
