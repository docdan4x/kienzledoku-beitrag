"""Keep Connect's certificate observations in the wizard, never in a profile."""
import json
import secrets
import subprocess
import time
from urllib.parse import urlsplit
from installer.windows_profiles import checked_url


def connection(cfg):
    try:
        target=checked_url(cfg['t2med_url'],True)
        port=cfg['cdn_port']
        if type(port) is not int or not 1<=port<=65535:
            raise ValueError
        if port==(urlsplit(target).port or 443):
            raise ValueError
        return dict(target=target,cdn_port=port,ca_file=cfg['ca_file'] if cfg['mode']!='server' else '')
    except (KeyError,ValueError,TypeError):
        raise ValueError('Bitte T2med-FHIR-Adresse und CDN-Port prüfen.') from None


def required(cfg):
    return cfg['mode']!='server' or bool(cfg['services'])


class Review:
    def __init__(self, binary):
        self.binary=binary
        self.snapshot=None

    def preview(self,cfg):
        self.snapshot=None
        target=connection(cfg)
        try:
            run=subprocess.run([str(self.binary),'--suite-certificates'],
                input=json.dumps({'t2med':target}).encode(),capture_output=True,timeout=30,
                check=True,creationflags=getattr(subprocess,'CREATE_NO_WINDOW',0))
            data=json.loads(run.stdout)
            if [r['module'] for r in data['reports']]!=['t2med','cdn'] or not isinstance(data['revision'],str):
                raise ValueError
            key=secrets.token_urlsafe(24)
            # A matching Windows pin is not evidence that the separate Linux
            # Connect already trusts this peer. Ask again for the service scope.
            service=cfg['mode']!='client' and bool(cfg.get('services'))
            for r in data['reports']:
                if service and r.get('allowed') and r.get('previous') and r['previous']==r.get('sha256'):
                    r['service_only']=True
                    r['can_pin']=True
            self.snapshot=(key,target,data,service)
            return dict(id=key,reports=data['reports'],reviewed=data['reviewed'])
        except (OSError,ValueError,KeyError,TypeError,subprocess.SubprocessError):
            raise ValueError('Connect konnte FHIR und CDN nicht prüfen. Adresse, CA und Connect-Einstellungen prüfen.') from None

    def approval(self,cfg):
        if not required(cfg):
            return dict(approved_pins=[],service_pins=[],review_revision='')
        pending=self.snapshot
        choice=cfg.get('tls_review')
        if not pending or not isinstance(choice,dict) or choice.get('id')!=pending[0] or connection(cfg)!=pending[1]:
            raise ValueError('Bitte unter Verbindungen die T2med-Zertifikate prüfen und die Auswahl bestätigen.')
        if pending[3]!=(cfg['mode']!='client' and bool(cfg.get('services'))):
            raise ValueError('Die Dienstauswahl hat sich geändert. Bitte Zertifikate erneut prüfen.')
        data=pending[2]
        if not 0<=time.time()-data['reviewed']<=300:
            raise ValueError('Die Prüfung ist abgelaufen. Bitte unter Verbindungen erneut prüfen.')
        modules=choice.get('modules')
        if not isinstance(modules,list) or modules not in ([],['t2med'],['cdn'],['t2med','cdn']):
            raise ValueError('Ungültige Zertifikatsauswahl.')
        pins=[]
        for r in data['reports']:
            if r['module'] in modules:
                if not r.get('can_pin') or r.get('error') or not r.get('sha256'):
                    raise ValueError('Dieses Zertifikat kann nicht freigegeben werden.')
                pins.append(dict(module=r['module'],address=r['address'],sha256=r['sha256'],
                                 previous=r.get('previous',''),reviewed=data['reviewed']))
        return dict(approved_pins=[p for p in pins if p['previous']!=p['sha256']],
                    service_pins=pins if pending[3] else [], review_revision=data['revision'])
