'use strict';
const token = location.hash.slice(1);
history.replaceState(null, '', '/');
const $ = id => document.getElementById(id);
const modules = {record:'Record',ocr:'OCR',sumup:'SumUp',befundwand:'Befundwand',sms:'SMS',datenpflege:'Datenpflege'};
let saved, model, changed = false, saving = false;
function message(text, kind='') {
  $('message').textContent = text;
  $('message').className = kind;
}
async function request(path, data) {
  const options = {headers:{'X-Connect-Session':token},cache:'no-store',redirect:'error',credentials:'omit'};
  if (data) {
    options.method='POST';
    options.headers['Content-Type']='application/json';
    options.body=JSON.stringify(data);
  }
  let response;
  try { response = await fetch('/api/'+path,options); }
  catch { throw Error('Sitzung beendet. Connect erneut öffnen.'); }
  const value = await response.json();
  if (!response.ok) {
    if (response.status===409 && (value.config_changed || (path!=='devices' && path!=='pairing'))) { $('discard').textContent='Neu laden'; $('discard').disabled=false; }
    throw Error(value.error || 'Eingaben prüfen.');
  }
  return value;
}
function el(name,cls,text) {
  const node=document.createElement(name);
  if(cls) node.className=cls;
  if(text) node.textContent=text;
  return node;
}
function button(text,cls,click) {
  const b=el('button',cls,text);
  b.type='button'; b.addEventListener('click',click);
  return b;
}
function buttons() {
  $('save').disabled=!changed || saving;
  $('discard').disabled=!changed || saving;
}
function mark() {
  changed=true;buttons();
  message('Ungespeicherte Änderungen');
}
function read() {
  model.t2med={
    target:$('target').value.trim(),ca_file:$('ca').value.trim(),
    cdn_port:Number($('port').value),
    launch_urls:$('aliases').value.split(/\r?\n/).map(x=>x.trim()).filter(Boolean)
  };
  return model;
}
const serverNames={...modules,t2med:'FHIR',cdn:'CDN'};
const formatTime=value=>new Date(value).toLocaleString('de-DE',{dateStyle:'medium',timeStyle:'short'});
const fingerprint=str=>str.toUpperCase().match(/../g).join(':');
function detailsFor(cert) {
  const dl=el('dl','certificate');
  const pair=(label,value,cls)=>{
    const dd=el('dd',cls);
    if(cls&&cls.startsWith('hash')){
      // Keep pairs of hex digits intact on narrow displays.
      for(let i=0;i<value.length;i+=24){
        if(i)dd.append(document.createElement('wbr'));
        dd.append(value.slice(i,i+24));
      }
    }else dd.textContent=value||'Keine Angabe';
    dl.append(el('dt','',label),dd);
  };
  pair('Inhaber',cert.subject);
  pair('Aussteller',cert.issuer);
  pair('Gültig ab',formatTime(cert.not_before));
  pair('Gültig bis',formatTime(cert.not_after));
  if(cert.approved_at)pair('Freigegeben',formatTime(cert.approved_at));
  if(cert.result)pair('Reguläre Prüfung',cert.result,cert.regular?'good':'attention');
  const replaced=cert.previous&&cert.previous!==cert.sha256;
  if(replaced)pair('Bisher · SHA-256',fingerprint(cert.previous),'hash old');
  pair(replaced?'Neu · SHA-256':'SHA-256',fingerprint(cert.sha256),'hash');
  return dl;
}
function renderPins(list){
  $('pin-count').textContent=list.length;
  $('pins').replaceChildren();
  if(!list.length)$('pins').append(el('p','empty','Noch keine Freigaben. Über „Verbindung prüfen“ kannst du ein Zertifikat einsehen und pinnen.'));
  for(const cert of list){
    const box=el('details','stored');
    const expired=new Date(cert.not_after)<=new Date();
    box.append(el('summary','',cert.address+(expired?' · abgelaufen':'')),detailsFor(cert));
    box.append(button('Freigabe widerrufen','danger',async e=>{
      if(changed){message('Bitte zuerst die übrigen Änderungen speichern oder verwerfen.','error');return;}
      if(!confirm('Freigabe für '+cert.address+' systemweit widerrufen? Danach gilt wieder die reguläre Zertifikatsprüfung.'))return;
      const btn=e.currentTarget;
      btn.disabled=true;
      $('settings').inert=true;
      try{
        render(await request('revoke',{revision:saved.revision,address:cert.address,sha256:cert.sha256}));
        message('Freigabe für '+cert.address+' widerrufen.','ok');
      }catch(err){message(err.message,'error');}
      finally{$('settings').inert=false;btn.disabled=false;}
    }));
    $('pins').append(box);
  }
}
function review(reports) {
  const dialog=$('review'), reportsBox=$('reports');
  $('review-status').textContent='';
  $('pair').replaceChildren();
  reportsBox.replaceChildren();
  $('review-notice').textContent='Vergleiche den Fingerabdruck vor der systemweiten Freigabe mit dem Zertifikat auf dem Server.'+(changed?' Beim Pinnen werden auch die aktuellen Einstellungen gespeichert.':'');
  async function approve(list){
    const approvals=list.map(r=>({module:r.module,review:r.review}));
    dialog.inert=true;
    $('review-status').textContent='Zertifikat wird erneut geprüft …';
    try{
      const data=await request('pin',{revision:saved.revision,config:read(),approvals});
      render(data);dialog.close();
      message('Systemweit freigegeben · '+list.map(c=>c.address).join(' und '),'ok');
    }catch(err){
      $('review-status').textContent=err.message;
      $('review-status').scrollIntoView({block:'nearest'});
      dialog.querySelectorAll('.approve').forEach(b=>b.disabled=true);
    }finally{dialog.inert=false;}
  }
  for(const cert of reports){
    const card=el('article','report');
    card.append(el('h3','',serverNames[cert.module]+' · '+cert.address));
    if(cert.error)card.append(el('p','blocked',cert.error));
    else{
      const changedPin=cert.previous&&cert.previous!==cert.sha256;
      const state=changedPin?'Gesperrt · Zertifikat geändert':cert.allowed?
        (cert.previous?'Freigegeben · Zertifikat stimmt überein':'Regulär vertrauenswürdig'):'Verbindung gesperrt';
      card.append(el('span',cert.allowed?'verified':'blocked',state),detailsFor(cert));
      if(cert.can_pin&&cert.review)card.append(button('Zertifikat pinnen','approve',()=>approve([cert])));
      else if(!cert.allowed)card.append(el('p','attention','Dieses Zertifikat kann nicht freigegeben werden.'));
    }
    reportsBox.append(card);
  }
  if(reports.length===2&&reports[0].address!==reports[1].address&&reports.every(c=>c.review&&c.can_pin)&&reports[0].sha256===reports[1].sha256){
    $('pair').append(el('p','','Beide Anschlüsse liefern dasselbe Zertifikat.'),button('FHIR und CDN gemeinsam pinnen','primary approve',()=>approve(reports)));
  }
  dialog.showModal();
  dialog.scrollTop=0;
}
$('review-close').onclick=()=>$('review').close();
$('review').onclose=()=>{$('reports').replaceChildren();$('pair').replaceChildren();};
$('review').oncancel=e=>{if($('review').inert)e.preventDefault();};
async function test(id,btn,role='') {
  btn.disabled=true;$('settings').inert=true;message('Prüfung läuft …');
  try {
    const result=await request('test',{module:id,role,revision:saved.revision,config:read()});
    if(result.certificates){review(result.certificates);message(changed?'Ungespeicherte Änderungen':'');}
    else message(result.message,'ok');
  }catch(e){message(e.message,'error');}
  finally{btn.disabled=false;$('settings').inert=false;}
}
function count() {
  const list=Object.values(model.modules);
  $('count').textContent=list.filter(x=>x.enabled||x.service?.enabled).length+' von '+list.length+' aktiv';
}
function row(id,name) {
  const m=model.modules[id], article=el('article'), head=el('div','row'), panel=el('div','panel');
  const label=el('span','badge'), toggle=el('input');
  toggle.type='checkbox';toggle.checked=m.enabled;
  if(!m.service)toggle.setAttribute('role','switch');
  toggle.setAttribute('aria-label',name+' aktivieren');
  panel.id='panel-'+id;panel.hidden=true;
  let directory;
  const expand=button('', '',()=>{
    panel.hidden=!panel.hidden;
    expand.setAttribute('aria-expanded',String(!panel.hidden));
    if(!panel.hidden)directory?.load();
  });
  expand.setAttribute('aria-controls',panel.id);expand.setAttribute('aria-expanded','false');
  expand.append(el('span','chevron'),el('span','',name));
  const refresh=()=>{
    const active=m.enabled||m.service?.enabled;
    label.textContent=m.service?(m.enabled?(m.service.enabled?'Beide Rollen':'Arbeitsplatz'):(m.service.enabled?'Dienst':'Aus')):'Lokal';
    article.classList.toggle('active',!!active);
    count();
  };
  toggle.onchange=()=>{
    m.enabled=toggle.checked;
    if(m.enabled&&panel.hidden) expand.click();
    controls();refresh();mark();
  };
  function field(key,title,placeholder,type='text') {
    const wrap=el('label','',title);
    const input=el('input'); input.type=type;input.spellcheck=false;input.autocomplete='off';
    input.value=m[key] || '';input.placeholder=placeholder;
    input.oninput=()=>{m[key]=input.value.trim();directory?.invalidate();};
    wrap.append(input);panel.append(wrap);
  }
  let draft={};
  function roleLine(box,title){
    const line=el('label','role-line');
    box.setAttribute('aria-label',name+' · '+title);
    line.append(box,el('span','',title));
    panel.append(line);
  }
  function controls(){
    directory=null;
    panel.replaceChildren();
    if(m.service){
      roleLine(toggle,'An diesem Arbeitsplatz verwenden');
      if(m.enabled)workstation();
      const service=el('input');
      service.type='checkbox';service.checked=m.service.enabled;
      service.onchange=()=>{m.service.enabled=service.checked;controls();refresh();mark();};
      roleLine(service,'Dienst auf diesem Rechner freigeben');
      if(m.service.enabled){
        const account=el('label','','Linux-Dienstkonto (optional)'), input=el('input');
        input.type='text';input.autocomplete='off';input.spellcheck=false;
        input.value=m.service.account||'';input.placeholder='Keine Kontobindung';
        input.oninput=()=>{m.service.account=input.value.trim();};
        account.append(input);panel.append(account);
        panel.append(el('p','', 'Der Installer richtet den '+name+'-Dienst ein. Der Dienst startet Connect für den T2med-Zugriff selbst.'));
        panel.append(button('Diensteinrichtung prüfen','test',e=>test(id,e.currentTarget,'service')));
      }
    }else workstation();
  }
  function workstation(){
    if(id==='ocr'||id==='befundwand'){
      const mode=el('select'), group=el('label','','Betriebsort am Arbeitsplatz');
      mode.append(new Option('Lokales Programm','local'),new Option('Über einen Server','server'));
      mode.value=m.mode;
      mode.onchange=()=>{
        draft[m.mode]={url:m.url,ca_file:m.ca_file,adapter:m.adapter};
        m.mode=mode.value;
        Object.assign(m,draft[m.mode]||{url:'',ca_file:'',adapter:''});
        controls();refresh();mark();panel.querySelector('select').focus();
      };
      group.append(mode);panel.append(group);
    }
    if(m.mode==='server'){
      field('url','Serveradresse',id==='datenpflege'?'https://server.praxis.local:8444':'https://server.praxis.local:8443','url');
      field('ca_file','CA-Datei für den Modulserver','Systemzertifikate verwenden');
      if(id!=='datenpflege')panel.append(el('p','','Connect übergibt den Aufruf an den '+name+'-Server und öffnet den Browser. Auch der Dienst auf diesem Rechner ist über seine HTTPS-Adresse erreichbar.'));
    }else if(id==='record'){
      panel.append(el('p','','Connect verwendet die vorhandene lokale Record-Installation.'));
    }else{
      field('adapter','Pfad zum Modulstarter','Absoluter Dateipfad');
    }
    panel.append(button(m.mode==='server'?'Verbindung prüfen':'Einrichtung prüfen','test',e=>test(id,e.currentTarget,m.service?'workstation':'')));
    if(id==='datenpflege'){
      directory=devicePanel(panel,m);
      if(!panel.hidden)directory.load();
    }
  }
  head.append(expand,label);
  if(!m.service)head.append(toggle);
  else head.classList.add('has-roles');
  article.append(head,panel);controls();refresh();
  return article;
}
function render(snapshot){
  const reopen=$('panel-datenpflege')?.hidden===false;
  saved=snapshot;model=JSON.parse(JSON.stringify(saved.config));
  const t=model.t2med;
  $('file').textContent='Systemweit auf diesem Rechner · '+saved.path;
  $('target').value=t.target;$('port').value=t.cdn_port;
  $('ca').value=t.ca_file;$('aliases').value=(t.launch_urls||[]).join('\n');
  renderPins(saved.certificates||[]);
  $('rows').replaceChildren(...Object.entries(modules).map(args=>row(...args)));
  $('settings').hidden=false;
  $('discard').textContent='Verwerfen';changed=!saved.revision;buttons();
  message(changed?'Ersteinrichtung mit „Speichern“ abschließen.':'');
  if(reopen)$('rows').querySelector('[aria-controls="panel-datenpflege"]').click();
}
async function load(){
  try {render(await request('config'));}
  catch(e){message(e.message,'error');}
}
$('settings').oninput=mark;
$('check').onclick=e=>test('t2med',e.currentTarget);
$('discard').onclick=load;
$('settings').onsubmit=async e=>{
  e.preventDefault();
  if(saving||!changed)return;
  saving=true;buttons();
  const data=read();
  $('settings').inert=true;
  try {render(await request('config',{revision:saved.revision,config:data}));message('Systemweit gespeichert.','ok');}
  catch(e){message(e.message,'error');}
  finally{saving=false;$('settings').inert=false;buttons();}
};
$('close').onclick=async()=>{
  if(changed&&!confirm('Ungespeicherte Änderungen verwerfen?'))return;
  try {await request('close',{});}catch{}
  changed=false;
  document.body.replaceChildren(el('main','wrap','Sitzung beendet. Du kannst dieses Fenster schließen.'));
};
window.onbeforeunload=e=>{if(changed){e.preventDefault();e.returnValue='';}};
load();
