'use strict';

// The list belongs to the practice. Only the default and legacy aliases are
// part of the local settings form. Every mutation uses the saved revision.
function devicePanel(panel,m){
  const revision=saved.revision, stored=saved.config.modules.datenpflege;
  const section=el('section','practice-devices');
  section.setAttribute('aria-label','iPads der Praxis');
  const head=el('div','title'), body=el('div'), status=el('p');
  const reload=button('Aktualisieren','test',()=>loadList());
  head.append(el('h3','','iPads der Praxis'),reload);
  status.setAttribute('role','status');
  section.append(head,el('p','','Die IP-Beschränkung ist am Server optional. Ohne Beschränkung kann jeder Rechner mit Zugriff auf den Dienst ohne Verwaltungs-PIN iPads für die gesamte Praxis hinzufügen oder löschen. Zum Koppeln am iPad benötigen Sie weiterhin den einmaligen Code.'),status,body);
  panel.append(section);
  let busy=false;
  const notify=(text,warning=false)=>{
    status.textContent=text;
    status.className=warning?'attention':'';
  };
  function ready(){
    return section.isConnected && revision && saved.revision===revision && stored.enabled &&
      m.enabled && stored.url===m.url && stored.ca_file===m.ca_file;
  }
  function canManage(){
    if(!ready() || changed || saving || busy){
      notify('Bitte zuerst die lokalen Einstellungen speichern oder verwerfen.',true);
      return false;
    }
    return true;
  }
  function lock(value){
    busy=value;
    section.setAttribute('aria-busy',String(value));
    reload.disabled=value;
    body.inert=value;
  }
  const call=(action,fields={})=>request('devices',{action,revision,...fields});
  function pair(device){
    if(!canManage())return;
    window.showPairing(device.tablet,revision,request,()=>loadList());
  }
  async function loadList(note='',warn=false){
    if(busy)return;
    if(!ready()){
      body.replaceChildren();
      notify('Die Serveradresse speichern, um die gemeinsamen iPads zu laden.');
      return;
    }
    lock(true);
    notify('iPads werden geladen …');
    try{
      const data=await call('list');
      if(!ready()){body.replaceChildren();notify('Bitte die Servereinstellungen speichern.');return;}
      draw(data.devices);
      notify(note || 'Anlegen und Löschen gelten sofort für die gesamte Praxis.',warn);
    }catch(error){
      body.replaceChildren();
      notify([note,error.message].filter(Boolean).join(' '),true);
    }finally{lock(false);}
  }
  async function remove(d){
    if(!canManage())return;
    if(!confirm('iPad „'+(d.label||d.tablet)+'“ (Nr. '+d.number+', '+d.tablet+') für die gesamte Praxis löschen? Die Kopplung wird aufgehoben.'))return;
    lock(true);
    let note,warning=false;
    try{
      await call('delete',{tablet:d.tablet,deviceRevision:d.revision,confirm:true});
      note='iPad praxisweit gelöscht. Lokale Zuordnungen bleiben zur Prüfung erhalten.';
    }catch(err){
      note=err.message;warning=true;
    }finally{lock(false);}
    await loadList(note,warning);
  }
  function addDialog(){
    if(!canManage())return;
    const modal=el('dialog','add-tablet'), form=el('form');
    modal.setAttribute('aria-labelledby','new-tablet-title');
    const title=el('h2','','iPad für die Praxis anlegen');
    title.id='new-tablet-title';
    const name=el('input'), number=el('input');
    name.required=true;name.maxLength=60;name.placeholder='Empfang links';
    number.inputMode='numeric';number.pattern='[1-9][0-9]{0,2}';
    number.maxLength=3;number.placeholder='Automatisch vergeben';
    const cancel=button('Abbrechen','quiet',()=>modal.close()), submit=el('button','primary','Anlegen und koppeln');
    submit.type='submit';
    form.append(title,el('p','','Das iPad erscheint an allen Arbeitsplätzen dieses Servers.'));
    for(const [text,input] of [['Name des iPads',name],['Nummer von 1 bis 999 (optional)',number]]){
      const label=el('label','',text);
      input.autocomplete='off';label.append(input);form.append(label);
    }
    const actions=el('div','actions');
    actions.append(cancel,submit);form.append(actions);
    modal.append(form);document.body.append(modal);
    modal.onclose=()=>modal.remove();
    form.onsubmit=async e=>{
      e.preventDefault();
      if(!name.value.trim()){name.focus();return;}
      if(!canManage()){modal.close();return;}
      const fields={label:name.value.trim()};
      if(number.value)fields.number=Number(number.value);
      modal.close();
      lock(true);
      let added,note;
      try{added=(await call('add',fields)).device;}
      catch(err){note=err.message;}
      finally{lock(false);}
      await loadList(note||'iPad angelegt.',!added);
      if(added && ready())pair(added);
    };
    modal.showModal();
    name.focus();
  }
  function draw(rows){
    body.replaceChildren();
    const local=m.devices || [];
    const selected=m.default_tablet || local.find(d=>d.number===m.default_device)?.tablet || '';
    const select=el('select'), group=el('label','local-default','Standardgerät an diesem Arbeitsplatz');
    select.append(new Option('Kein festes Standardgerät',''));
    const missing=selected && !rows.some(d=>d.tablet===selected);
    if(missing)select.append(new Option('Nicht mehr vorhanden · '+selected,selected));
    for(const d of rows)select.append(new Option(d.number+' · '+(d.label||d.tablet),d.tablet));
    select.value=selected;
    select.onchange=()=>{
      m.default_tablet=select.value;
      m.default_device='';
      mark();
      draw(rows);
      notify('Das Standardgerät mit „Speichern“ für diesen Rechner übernehmen.');
    };
    group.append(select);
    body.append(group);
    if(missing)body.append(el('p','attention','Das bisherige Standardgerät fehlt. Bitte ein neues auswählen. Connect weicht nicht auf ein anderes iPad aus.'));
    else if(!selected)body.append(el('p','',rows.length===1 && !local.length?
      'Ohne Gerätenummer startet das einzige iPad.':
      'Ohne Standardgerät bitte die Gerätenummer in T2med angeben.'));
    if(!rows.length)body.append(el('p','','Noch keine iPads auf diesem Server.'));
    for(const d of rows){
      const row=el('div','tablet-row'), meta=el('div','tablet-info');
      meta.append(el('strong','',d.number+' · '+(d.label||d.tablet)),el('small','',d.tablet));
      const tag=el('span',d.paired?'verified':'pending',d.paired?'Gekoppelt':'Nicht gekoppelt');
      const actions=el('div','tablet-actions');
      if(!d.paired)actions.append(button('iPad koppeln','test',()=>pair(d)));
      const del=button('Löschen','danger',()=>remove(d));
      del.setAttribute('aria-label',(d.label||d.tablet)+' praxisweit löschen');
      actions.append(del);
      row.append(meta,tag,actions);
      body.append(row);
    }
    const add=button('iPad hinzufügen','test',addDialog);
    add.disabled=rows.length>=999;
    body.append(add);
    if(local.length){
      const info=el('div','local-devices');
      info.append(el('strong','','Bisherige Nummern an diesem Arbeitsplatz'),
        el('p','','Diese Zuordnungen haben bei geraet=N Vorrang vor den Nummern der Praxis.'));
      for(const d of local){
        const current=rows.find(v=>v.tablet===d.tablet);
        const title='geraet='+d.number+' → '+(current?.label||d.label||d.tablet);
        const line=el('div','local-alias');
        line.append(el('span',current?'':'attention',title+(current?' · Praxis-Nr. '+current.number:' · nicht mehr vorhanden')));
        line.append(button('Zuordnung aufheben','quiet',()=>{
          if(!confirm('Lokale Zuordnung für geraet='+d.number+' aufheben? Nach dem Speichern gilt für diese Nummer die zentrale Zuordnung. Das iPad bleibt in der Praxisliste.'))return;
          if(m.default_device===d.number){m.default_tablet=d.tablet;m.default_device='';}
          m.devices=local.filter(v=>v!==d);draw(rows);mark();
        }));
        info.append(line);
      }
      body.append(info);
    }
  }
  function invalidate(){
    if(!ready()){
      body.replaceChildren();
      notify('Bitte die neue Serververbindung prüfen und speichern.');
    }
  }
  return {load:loadList,invalidate};
}
