'use strict';
(() => {
  const standalone = document.body.classList.contains('pair-standalone');
  window.showPairing = (tablet,revision,request,onClose) => {
    const box=document.createElement('dialog');
    box.className='pair-dialog';
    box.setAttribute('aria-labelledby','pair-title');
    box.innerHTML=`
      <div class="pair-head">
        <img src="/connect.svg" width="46" height="46" alt="">
        <div><p>KienzleDoku Connect · iPad koppeln</p><h2 id="pair-title">iPad koppeln</h2></div>
      </div>
      <section class="pair-details" hidden>
        <img class="pair-qr" alt="QR-Code zur Kopplungsseite">
        <div><h3>1. Mit der iPad-Kamera scannen</h3>
          <p>Oder diese Adresse in Safari öffnen</p><code class="pair-url"></code>
          <h3>2. Einmalcode eingeben</h3>
          <strong class="pair-pin"></strong><p class="pair-until"></p>
        </div>
      </section>
      <p class="pair-help" hidden>Bei der Ersteinrichtung die Datenpflege-CA auf dem iPad installieren und unter „Einstellungen → Allgemein → Info → Zertifikatsvertrauenseinstellungen“ das volle Vertrauen aktivieren.</p>
      <p class="pair-state" role="status" aria-live="polite">Kopplung wird vorbereitet …</p>
      <div class="pair-actions"><button type="button" class="quiet" autofocus>Abbrechen</button>
        <button type="button" class="test" hidden>Neuen Code erzeugen</button></div>`;
    document.body.append(box);
    const get=selector=>box.querySelector(selector);
    const cancel=get('.quiet'), renew=get('.test'), state=get('.pair-state');
    let dialog='', polling, expiry, busy=false, closed=false, paired=false, closing=false;
    const message=(text,kind='')=>{state.textContent=text;state.className='pair-state '+kind;};
    function clear(){
      clearTimeout(polling);clearTimeout(expiry);
      get('.pair-details').hidden=get('.pair-help').hidden=true;
      get('.pair-pin').textContent=get('.pair-url').textContent='';
      get('.pair-qr').removeAttribute('src');
    }
    function finish(){
      if(closed)return;
      closed=true;clear();dialog='';
      window.removeEventListener('pagehide',finish);
      box.close();box.remove();
      if(onClose)onClose(paired);
    }
    function expired(){
      clear();
      message('Dieser Code ist nicht mehr gültig. Bitte einen neuen Code erzeugen.','warn');
    }
    async function send(action){
      if(busy||closed)return;
      busy=true;renew.disabled=true;
      clearTimeout(polling);
      if(action!=='status')clear();
      if(action==='renew')message('Neuer Code wird angefordert …');
      try{
        const data=await request('pairing',{tablet,revision,action,dialog});
        if(closed)return;
        if(data.paired){
          paired=true;clear();renew.hidden=true;
          get('#pair-title').textContent='iPad gekoppelt';
          message((data.label||data.tablet)+' ist mit Datenpflege verbunden. Für den nächsten Vorgang den T2med-Link erneut aufrufen.','done');
          cancel.textContent='Schließen';
          polling=setTimeout(finish,2300);
          return;
        }
        if(action==='cancel')return finish();
        if(data.stale)return expired();
        if(action!=='status'){
          dialog=data.dialog;
          const until=new Date(data.expires*1000);
          renew.hidden=false;
          get('#pair-title').textContent=[data.label,data.tablet].filter(Boolean).join(' · ');
          if(until<=new Date())return expired();
          get('.pair-qr').src=data.qr;
          get('.pair-url').textContent=data.url;
          get('.pair-pin').textContent=data.pin.slice(0,3)+' '+data.pin.slice(3);
          get('.pair-until').textContent='Gültig bis '+until.toLocaleTimeString('de-DE',{hour:'2-digit',minute:'2-digit'})+' Uhr';
          get('.pair-details').hidden=get('.pair-help').hidden=false;
          message('Warte auf die Bestätigung vom iPad …','waiting');
          expiry=setTimeout(expired,until-Date.now());
        }
        if(!get('.pair-details').hidden)polling=setTimeout(()=>send('status'),3000);
      }catch(error){
        clear();renew.hidden=true;
        if(action==='cancel'){
          closing=false;dialog='';cancel.textContent='Schließen';
          message('Abbruch nicht bestätigt. Der Code kann bis zum Ablauf gültig bleiben.','warn');
        }else{
          message(error.message,'warn');
          if(!dialog)cancel.textContent='Schließen';
        }
      }finally{
        busy=false;renew.disabled=false;
        if(closing&&!closed&&!paired)stop();
      }
    }
    function stop(){
      if(paired)return finish();
      closing=true;clear();
      if(busy)return;
      if(dialog)send('cancel');else finish();
    }
    cancel.onclick=stop;
    renew.onclick=()=>send('renew');
    box.oncancel=e=>{e.preventDefault();stop();};
    window.addEventListener('pagehide',finish,{once:true});
    box.showModal();
    send('start');
  };
  if(standalone){
    const session=location.hash.slice(1);
    history.replaceState(null,'','/pairing');
    async function post(path,data){
      try{
        const response=await fetch('/api/'+path,{method:'POST',cache:'no-store',redirect:'error',
          credentials:'omit',headers:{'X-Connect-Session':session,'Content-Type':'application/json'},
          body:JSON.stringify(data)});
        const result=await response.json();
        if(!response.ok)throw new Error(result.error||'Kopplung nicht verfügbar.');
        return result;
      }catch(e){
        if(e instanceof TypeError)throw new Error('Verbindung zu Connect beendet. Bitte den T2med-Link erneut aufrufen.');
        throw e;
      }
    }
    window.showPairing('','',post,async paired=>{
      const end=document.getElementById('pair-finished');
      end.querySelector('p').textContent=paired?'iPad gekoppelt. Fenster schließen und die Datenpflege erneut in T2med starten.':'Kopplung beendet. Dieses Fenster kann geschlossen werden.';
      end.hidden=false;
      try{await post('close',{});}catch{}
      window.close();
    });
  }
})();
