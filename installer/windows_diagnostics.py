"""Local diagnostics. Never archive arbitrary files, command lines or HTTP bodies."""
from datetime import datetime
import io
import json
import os
from pathlib import Path
import platform
import re
import subprocess
import tempfile
import zipfile

STAGES={'prepare':'Vorbereitung','windows':'Windows und WSL','service':'Serverdienst',
        'firewall':'Firewall der Fachdienste','network':'Commander im Netzwerk',
        'workstation':'Connect und Arbeitsplatz','desktop':'Anwendungen und Startmenü'}
PHASES={'features','wsl','modules','start','verify','network','download','models','server',
        'ready','error','initializing','admin_wait','admin_prompt','install','storage'}
CODES=('ConnectionRefused','ConnectionClosed','TimedOut','Timeout','ConnectFailure','NameResolutionFailure',
       'ReceiveFailure','UnauthorizedAccessException','AccessDenied','WebException',
       'PermissionDenied','SocketException','NoApplicablePorts','AddressAlreadyInUse','TimeoutException')
EVENTS=('Windows-Endpunkt lokal geprüft','Windows-Dienst und ausgewählte Server sind bereit.',
        'SERVER_STOPPED','SERVER_READY','SERVER_INSTALL_OK','Firewallregel aktiv',
        'Synthetische Audiokette','Server starten und Bereitschaft prüfen','WSL2-Voraussetzungen',
        'Fachdienste mit Connect einrichten','Weiterleitung','Modelldatei wiederverwenden')
DIALOG=r"""
$ErrorActionPreference='Stop'
Add-Type -AssemblyName System.Windows.Forms
[Console]::OutputEncoding=New-Object Text.UTF8Encoding($false)
$d=New-Object Windows.Forms.SaveFileDialog
$d.Title='KienzleDoku-Diagnose speichern'
$d.Filter='ZIP-Archiv (*.zip)|*.zip'
$d.DefaultExt='zip';$d.AddExtension=$true;$d.OverwritePrompt=$true;$d.RestoreDirectory=$true
$d.FileName='KienzleDoku-Diagnose-VERSION-'+(Get-Date -Format 'yyyy-MM-dd-HHmm')+'.zip'
try{if($d.ShowDialog() -eq 'OK'){[Console]::Write($d.FileName)}}finally{$d.Dispose()}
"""
NETWORK=r"""
$ErrorActionPreference='Stop'
$s=@{}
foreach($name in 'KienzleDoku','iphlpsvc','WslService'){
  try{$s[$name]=(Get-Service $name).Status.ToString()}catch{$s[$name]='unknown'}
}
try{$s.Listen=@(Get-NetTCPConnection -State Listen | ForEach-Object {$_.LocalPort} | Sort-Object -Unique)}catch{}
try{$s.Rule=[string](Get-NetFirewallRule -Name 'kienzledoku-server-8185' -PolicyStore ActiveStore).Enabled}catch{}
try{$s.WslRule=[string](Get-NetFirewallRule -Name 'KienzleDoku-WSL-8185' -PolicyStore ActiveStore -ErrorAction Stop).Enabled}catch{}
try{$s.WslHyperV=[string](Get-NetFirewallHyperVRule -Name 'KienzleDoku-WSL-HV-8185' -PolicyStore ActiveStore -ErrorAction Stop).Enabled}catch{}
try{$s.Proxy=[bool]([Net.WebRequest]::DefaultWebProxy -and ![Net.WebRequest]::DefaultWebProxy.IsBypassed([uri]('http://'+$env:KD_DIAG_IP+':8185/')))}catch{}
$s | ConvertTo-Json -Compress
"""

def shell(exe, script, seconds=None, ip='127.0.0.1'):
    return subprocess.run([exe,'-NoLogo','-NoProfile','-STA','-NonInteractive','-Command',script],
        capture_output=True,check=True,timeout=seconds,env=dict(os.environ,KD_DIAG_IP=ip),
        creationflags=getattr(subprocess,'CREATE_NO_WINDOW',0)).stdout.decode('utf-8-sig').strip()

# Positive lists only. Do not copy raw CLI/exception text or free-form rule names.
FIREWALL_STATES = frozenset("""
    Enforced Full ProfileInactive InactiveProfile OK Error Unknown Invalid
    NoApplicablePorts PartiallyEnforced NotEnforced NotApplicable
    FirewallOffInProfile FirewallOff CategoryOff DisabledObject Disabled
    LocalAddressResolutionEmpty RemoteAddressResolutionEmpty
    LocalPortResolutionEmpty RemotePortResolutionEmpty InterfaceResolutionEmpty
    ApplicationResolutionEmpty RemoteMachineEmpty RemoteUserEmpty
    LocalGlobalOpenPortsDisallowed LocalAuthorizedApplicationsDisallowed
    LocalFirewallRulesDisallowed LocalConsecRulesDisallowed NotTargetPlatform
    OptimizedOut LocalUserEmpty TransportMachinesEmpty TunnelMachinesEmpty
    TupleResolutionEmpty
""".split())
FIREWALL_RESULTS = {'active':'wirksam','missing':'fehlt','mismatch':'abweichend',
                    'restricted':'deaktiviert oder eingeschränkt','unconfirmed':'Wirkung nicht bestätigt'}


def firewall_details(status):
    checks=status.get('firewall_checks')
    if not isinstance(checks,list):checks=[]
    result=[]
    for row in checks[:16]:
        if not isinstance(row,dict):continue
        layer=row.get('layer')
        port=row.get('port')
        decision=row.get('result')
        if (layer not in ('Windows','Hyper-V') or type(port) is not int or not 1<=port<=65535
                or not isinstance(decision,str) or decision not in FIREWALL_RESULTS):
            continue
        states=row.get('states')
        if not isinstance(states,list):states=[]
        safe=[s if isinstance(s,str) and (s in FIREWALL_STATES or re.fullmatch(r'[0-9]{1,3}',s))
              else 'Unknown' for s in states[:16]]
        result.append({'Firewall':layer,'TCP-Port':port,'Ergebnis':FIREWALL_RESULTS[decision],
                       'Status':safe,'Abfrage':'Get-NetFirewallHyperVRule' if layer=='Hyper-V' else 'Get-NetFirewallRule'})
    return sorted(result,key=lambda r:(r['TCP-Port'],r['Firewall']))


def code(text):
    if text=='Status':return 'Status'
    match=re.search(r'\b(?:HTTP [1-5]\d\d|'+ '|'.join(CODES)+r')\b',str(text))
    return match.group(0) if match else ''

def limited(path,n=65536):
    try:
        if path.is_symlink() or not path.is_file():return ''
        with path.open('rb') as f:
            f.seek(max(0,path.stat().st_size-n))
            return f.read(n).decode('utf-8-sig',errors='replace')
    except OSError:return ''

def events(log):
    for line in log.splitlines():
        stamp=re.match(r'^\[(\d{4}-\d\d-\d\d \d\d:\d\d:\d\d)\]',line)
        if not stamp:continue
        marker=next((x for x in EVENTS if x in line),None)
        if not marker:
            match=re.search(r'netsh.exe interface portproxy (add|delete|show) v4tov4',line)
            marker=('portproxy '+match[1]) if match else code(line)
        if marker:yield stamp[1]+' '+marker

def archive(version, root, status, network, ports):
    info={'Version':version,'Windows':re.sub(r'[^.0-9]','',platform.version())[:32],
          'Zeit':datetime.now().astimezone().isoformat(timespec='seconds'),
          'Schritt':STAGES.get(status.get('stage'),'Vorbereitung'),
          'Abgeschlossen':[STAGES[k] for k in status.get('completed',[]) if k in STAGES],
          'Phase':status['phase'] if status.get('phase') in PHASES else 'unbekannt',
          'Fehlercode':code(status.get('error','')),'Erfolg':status.get('done') is True}
    net={k:network[k] for k in ('KienzleDoku','iphlpsvc','WslService','Rule','WslRule','WslHyperV') if network.get(k) in
         ('Running','Stopped','StartPending','StopPending','Paused','True','False','unknown')}
    if isinstance(network.get('Listen'),list):
        net['Aktive Ports']=sorted(set(ports).intersection(x for x in network['Listen'] if type(x) is int))
    if type(network.get('Proxy')) is bool:net['Windows-Proxy für LAN']=network['Proxy']
    data={'Setup.json':info,'Netzwerk.json':net}
    checks=firewall_details(status)
    if checks:data['Firewall.json']=checks
    if status.get('stage')=='firewall' and not info['Erfolg']:
        info['Phase']='firewall'
        failure=next((x for x in checks if x['Ergebnis']!='wirksam'),None)
        if failure:
            detail=', '.join(failure['Status']) or failure['Ergebnis']
            info['Fehlercode']=f"{failure['Firewall']} TCP {failure['TCP-Port']} / {detail}"
        else:
            # Even an error before rule enumeration can identify a port.
            match=re.search(r'Firewall für TCP ([0-9]{1,5}(?:, [0-9]{1,5}){0,7})\b',str(status.get('error','')))
            if match:info['Firewall-Ports']=match[1]
            if not info['Fehlercode']:info['Fehlercode']='Firewallprüfung'

    if root:
        for name in ('Lokal','LAN'):
            try:
                raw=json.loads(limited(root/'Logs'/('commander-'+name+'.json')))
                if not isinstance(raw,dict):continue
                result={k:raw[k] for k in ('Listener','Http') if type(raw.get(k)) is bool}
                result['Code']=code(raw.get('Code'))
                if name=='LAN':
                    if raw.get('Mode') in ('mirrored','portproxy'):
                        result['Verbindung']=raw['Mode']
                    if raw.get('Repair') in ('none','rebuilt','failed'):
                        result['Reparatur']=raw['Repair']
                    result['Erster Fehler']=code(raw.get('FirstCode'))
                if type(raw.get('Attempts')) is int:result['Versuche']=min(1000,max(0,raw['Attempts']))
                if raw.get('Result') in ('ok','failed'):result['Ergebnis']=raw['Result']
                if re.fullmatch(r'[0-9T.:+-]{19,36}',str(raw.get('Time',''))):result['Zeit']=raw['Time']
                data['Commander-'+name+'.json']=result
            except (OSError,ValueError,TypeError):pass
        for folder in ('Config','Logs'):
            data[folder+'-Ereignisse.txt']='\n'.join(list(events(limited(root/folder/'installation.log',524288)))[-150:]) or 'Keine lesbaren Ereignisse'
    if status.get('stage')=='network' and not info['Erfolg']:
        info['Phase']='network'
        if not info['Fehlercode']:
            info['Fehlercode']='Commander-Netzwerkprüfung'
    out=io.BytesIO()
    with zipfile.ZipFile(out,'w',zipfile.ZIP_DEFLATED) as z:
        for name,obj in data.items():
            z.writestr(name,obj if isinstance(obj,str) else json.dumps(obj,ensure_ascii=False,indent=2))
    return out.getvalue()

def save(exe,version,status,root,ip,ports):
    try:
        dest=shell(exe,DIALOG.replace('VERSION',version))
        if not dest:return {'cancelled':True}
        target=Path(dest)
        if target.suffix.lower()!='.zip' or not target.is_absolute() or target.is_symlink():
            raise ValueError('Bitte eine ZIP-Datei auswählen.')
        try:network=json.loads(shell(exe,NETWORK,20,ip))
        except (ValueError,OSError,subprocess.SubprocessError):network={}
        payload=archive(version,root,status,network,ports)
        temp=None
        try:
            with tempfile.NamedTemporaryFile(dir=target.parent,delete=False) as f:
                temp=Path(f.name);f.write(payload)
            os.replace(temp,target)
        finally:
            if temp:temp.unlink(missing_ok=True)
        return {'path':str(target)}
    except (OSError,subprocess.SubprocessError):
        raise ValueError('Diagnose konnte nicht gespeichert werden. Speicherort und Zugriffsrechte prüfen.') from None
