"""Portable, allow-listed preferences. Rebuild machine settings on the destination."""
import ipaddress
import json
import os
from pathlib import Path
import re
import tempfile
from urllib.parse import urlsplit
from installer.windows_suite import PORTS

# Patch releases share the 2.1 profile schema and pending setup file.
FORMAT = 'kienzledoku-windows-2.1'
FLAGS = ('commander','record','diktat','sms','keep_downloads')
FIELDS = (*FLAGS,'mode','services','workstations','module_urls','t2med_url','cdn_port')
PENDING = 'auswahl-2.1.json'


def checked_url(text, fhir=False):
    if not text and not fhir and isinstance(text,str):
        return ''
    if (not isinstance(text,str) or not text.isascii() or len(text)>512 or
            any(ord(c)<33 or ord(c)==127 or c in '\\%?#@' for c in text)):
        raise ValueError
    parsed=urlsplit(text)
    host=parsed.hostname
    if (not host or parsed.scheme!='https' or parsed.netloc.endswith(':') or parsed.port==0
            or parsed.path not in (('/aps/fhir/api/r4','/aps/fhir/api/r4/') if fhir else ('','/'))):
        raise ValueError
    if '[' in parsed.netloc and not re.fullmatch(r'\[[0-9A-Fa-f:.]+\](?::[0-9]+)?',parsed.netloc):
        raise ValueError
    if ':' in host or re.fullmatch(r'[\d.]+',host):
        if ipaddress.ip_address(host).is_unspecified:
            raise ValueError
    elif len(host)>253 or not all(re.fullmatch(r'[a-z0-9](?:[a-z0-9-]{0,61}[a-z0-9])?',part)
                                for part in host.rstrip('.').split('.')):
        raise ValueError
    return text.rstrip('/')


def import_profile(profile):
    try:
        if (not isinstance(profile,dict) or set(profile)!={'format','selection'} or profile['format']!=FORMAT):
            raise ValueError
        data=profile['selection']
        if (not isinstance(data,dict) or set(data)!=set(FIELDS) or
                data['mode'] not in ('server','client','combined') or
                not all(type(data[k]) is bool for k in FLAGS) or
                type(data['cdn_port']) is not int or not 1<=data['cdn_port']<=65535 or
                not isinstance(data['module_urls'],dict) or set(data['module_urls'])!=set(PORTS)):
            raise ValueError
        result={k:data[k] for k in (*FLAGS,'mode','cdn_port')}
        for role in ('services','workstations'):
            items=data[role]
            if not isinstance(items,list) or len(set(items))!=len(items) or not set(items)<=set(PORTS):
                raise ValueError
            result[role]=list(items)
        result['module_urls']={k:checked_url(data['module_urls'][k]) for k in PORTS}
        result['t2med_url']=checked_url(data['t2med_url'],True)
        return result
    except (ValueError,TypeError,KeyError):
        raise ValueError('Profil oder Serveradresse ungültig. Bitte ein Windows-Profil der Reihe 2.1 verwenden.') from None


def export_profile(cfg):
    raw={'format':FORMAT,'selection':{k:cfg.get(k) for k in FIELDS}}
    return {'format':FORMAT,'selection':import_profile(raw)}


def checkpoint(folder,cfg):
    profile=export_profile(cfg)
    folder.mkdir(parents=True,exist_ok=True)
    with tempfile.NamedTemporaryFile(dir=folder,delete=False) as out:
        path=Path(out.name)
        out.write(json.dumps(profile).encode())
    try:
        os.replace(path,folder/PENDING)
    finally:
        path.unlink(missing_ok=True)


def previous(folder):
    if not folder:
        return None
    path=folder/PENDING
    try:
        if path.is_file() and not path.is_symlink() and path.stat().st_size<=16384:
            return import_profile(json.loads(path.read_bytes()))
    except (ValueError,OSError,RecursionError):
        pass
    return None


CURSOR='fortschritt-2.1.json'

def note(folder,stage,done):
    from installer.windows_diagnostics import STAGES
    data={'stage':stage,'completed':[v for v in done if v in STAGES]}
    with tempfile.NamedTemporaryFile(dir=folder,delete=False) as out:
        path=Path(out.name)
        out.write(json.dumps(data).encode())
    try:os.replace(path,folder/CURSOR)
    finally:path.unlink(missing_ok=True)


def progress(folder):
    from installer.windows_diagnostics import STAGES
    if not previous(folder):return None
    try:
        p=folder/CURSOR
        if not p.is_symlink() and p.stat().st_size<2048:
            value=json.loads(p.read_bytes())
            if value['stage'] in STAGES and isinstance(value['completed'],list):
                return dict(step=STAGES[value['stage']],completed=[STAGES[k] for k in value['completed'] if k in STAGES])
    except (OSError,ValueError,TypeError,KeyError):pass
    return dict(step='Bestand einer früheren Installation prüfen',completed=[])
