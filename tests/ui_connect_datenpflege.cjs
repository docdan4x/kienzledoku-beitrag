// Optional integration with a local, unmodified Datenpflege 1.1 source tree.
// No production config, application, keys, real iPads or external services.
'use strict';
const {chromium}=require('playwright');
const {spawn,execFileSync}=require('node:child_process');
const fs=require('node:fs'),path=require('node:path'),os=require('node:os');
const {once}=require('node:events');
const {randomBytes}=require('node:crypto');
const https=require('node:https'),http=require('node:http'),net=require('node:net');
const assert=require('node:assert/strict');
const root=path.resolve(process.env.KD_TEST_DATENPFLEGE_ROOT);
const binary=process.env.KD_TEST_CONNECT20;
const tmp=fs.mkdtempSync(path.join(os.tmpdir(),'connect-practice-'));
const cert=path.join(__dirname,'fixtures/localhost-cert.pem');
const children=[],errors=[];
let browser,front,php,origin;
let denyManagement=true;
const target='https://practice.invalid/aps/fhir/api/r4';
const timeout=ms=>new Promise(resolve=>setTimeout(resolve,ms));
async function startPractice(){
  for(const name of ['tablets','runtime','devices','pending','images'])fs.mkdirSync(path.join(tmp,name));
  const config=path.join(tmp,'practice.toml');
  fs.writeFileSync(path.join(tmp,'key'),randomBytes(32));
  fs.writeFileSync(config,'[app]\nstate_dir = "'+tmp+'"\nruntime_dir = "'+tmp+'/runtime"\nsecret_file = "'+tmp+'/key"\nimages_dir = "'+tmp+'/images"\n');
  const reserve=net.createServer().listen(0,'127.0.0.1');
  await once(reserve,'listening');
  const port=reserve.address().port;
  await new Promise(resolve=>reserve.close(resolve));
  php='http://127.0.0.1:'+port;
  const server=spawn('php',['-S','127.0.0.1:'+port,'-t',path.join(root,'server/public'),path.join(root,'tests/router.php')],
    {cwd:tmp,env:{...process.env,DATENPFLEGE_CONFIG:config},stdio:'ignore'});
  children.push(server);
  for(let i=0;i<80;i++){
    try{if((await fetch(php+'/pair.php')).ok)break;}catch{}
    if(i===79)throw Error('PHP fixture failed to start');
    await timeout(60);
  }
  front=https.createServer({cert:fs.readFileSync(cert),key:fs.readFileSync(path.join(__dirname,'fixtures/localhost-key.pem'))},
    (req,res)=>{
      assert(['/devices.php','/pairing.php'].includes(req.url),'no patient launch during pairing or after deletion');
      assert.equal(req.method,'POST');
      assert.equal(req.headers['x-kienzledoku-connect'],'datenpflege/1.1');
      for(const field of ['origin','cookie','authorization','sec-fetch-site','x-api-key'])assert(!(field in req.headers));
      if(denyManagement){
        res.writeHead(403,{'Content-Type':'text/html'});
        res.end('<html>SENSITIVE</html>');
        return;
      }
      const upstream=http.request(php+req.url,{method:'POST',headers:req.headers},reply=>{
        res.writeHead(reply.statusCode,{'Content-Type':'application/json'});reply.pipe(res);
      });
      upstream.on('error',()=>res.destroy());
      req.pipe(upstream);
    });
  front.listen(0,'127.0.0.1');await once(front,'listening');
  origin='https://127.0.0.1:'+front.address().port;
}
function desk(name){
  const file=path.join(tmp,name+'.toml');
  const env={...process.env,KD_TEST_SYSTEM_FILE:file,KIENZLEDOKU_CONFIG_DIR:tmp};
  assert.equal(execFileSync(binary,['--config-path'],{env,encoding:'utf8'}).trim(),file);
  fs.writeFileSync(file,'version = 2\n[t2med]\ntarget = "'+target+'"\ncdn_port = 16570\n[record]\nmode="local"\n[ocr]\nmode="server"\n[sumup]\nmode="server"\n[befundwand]\nmode="server"\n[sms]\nmode="local"\n[datenpflege.workstation]\nenabled=true\nmode="server"\nurl="'+origin+'"\nca_file="'+cert+'"\n');
  return env;
}
async function open(env,link=false){
  const app=spawn(binary,[link?'--test-datenpflege-link':'--settings-headless'],{env,stdio:['pipe','pipe','ignore']});
  children.push(app);
  app.stdin.end(link?'kienzledoku://?kontextId=private-ctx&oAuthToken=synthetic-token&fhirBasisUrl='+encodeURIComponent(target)+'&aktion=datenpflege&geraet=2':'');
  let first='';
  for await(const part of app.stdout){first+=part;if(first.includes('#'))break;}
  assert(!first.includes('synthetic-token')&&!first.includes('private-ctx'));
  const entry=first.match(/http:\/\/127\.0\.0\.1:\d+\/\S*#\S+/)?.[0];
  assert(entry,'local settings or pairing link required');
  const page=await browser.newPage({viewport:{width:1120,height:1550}});
  page.setDefaultTimeout(7500);
  page.on('pageerror',err=>errors.push(err.message));
  if(link){
    const u=new URL(entry);
    assert.equal(u.pathname,'/pairing');
    const headers={'X-Connect-Session':u.hash.slice(1),Origin:u.origin,'Content-Type':'application/json'};
    assert.equal((await fetch(u.origin+'/api/config',{headers})).status,403);
    assert.equal((await fetch(u.origin+'/api/devices',{method:'POST',headers,body:'{}'})).status,403);
    assert.equal((await fetch(u.origin+'/api/pairing',{method:'POST',headers,body:JSON.stringify({action:'start',tablet:'other'})})).status,403);
  }
  await page.goto(entry);
  if(!link)await page.click('[aria-controls="panel-datenpflege"]');
  return page;
}
const pairPin=async page=>{
  await page.waitForSelector('.pair-pin');
  const pin=(await page.innerText('.pair-pin')).replace(' ','');
  assert(/^\d{6}$/.test(pin));
  return pin;
};
const click=(page,name)=>page.getByRole('button',{name,exact:true}).click();
async function add(page,label){
  await click(page,'iPad hinzufügen');
  await page.getByLabel('Name des iPads').fill(label);
  await page.getByLabel('Nummer von').fill('2');
  await click(page,'Anlegen und koppeln');
  await page.waitForSelector('.pair-pin');
  const url=new URL(await page.innerText('.pair-url'));
  assert.equal(url.origin,origin);assert.equal(url.pathname,'/pair.php');
  assert.deepEqual([...url.searchParams.keys()],['tablet']);
  const id=url.searchParams.get('tablet');
  await page.keyboard.press('Escape');
  await page.waitForSelector('.pair-dialog',{state:'detached'});
  return id;
}
async function run(){
  await startPractice();
  browser=await chromium.launch({executablePath:process.env.CHROME_BIN||undefined,headless:true,args:['--disable-background-networking']});
  const first=desk('one'),second=desk('two');
  const a=await open(first);
  const panel=a.locator('.practice-devices');
  await panel.getByText(/Zugriff auf die iPad-Verwaltung abgelehnt/).waitFor();
  const notice=await panel.innerText();
  assert.match(notice,/IP-Beschränkung ist am Server optional/);
  assert.match(notice,/ohne Verwaltungs-PIN/);
  assert.match(notice,/Falls der Server den Zugriff beschränkt/);
  assert(!notice.includes('SENSITIVE')&&!notice.includes('muss die IP-Adresse'));
  denyManagement=false;
  await panel.getByRole('button',{name:'Aktualisieren',exact:true}).click();
  await panel.getByText('Noch keine iPads auf diesem Server.').waitFor();
  const b=await open(second);
  await b.getByText('Noch keine iPads auf diesem Server.').waitFor();
  const id=await add(a,'Empfang rechts');
  await click(b,'Aktualisieren');
  await b.locator('.tablet-row .pending').waitFor();
  await b.getByLabel('Standardgerät an diesem Arbeitsplatz').selectOption(id);
  await b.click('#save');
  await b.getByText('Systemweit gespeichert.').waitFor();
  assert(fs.readFileSync(second.KD_TEST_SYSTEM_FILE,'utf8').includes(id));
  assert(!fs.readFileSync(first.KD_TEST_SYSTEM_FILE,'utf8').includes(id));
  const dialog=await open(second,true);
  const old=await pairPin(dialog);
  await click(dialog,'Neuen Code erzeugen');
  const renewed=await pairPin(dialog);
  assert(old!==renewed);
  const pair=pin=>fetch(php+'/pair.php',{method:'POST',redirect:'manual',body:new URLSearchParams({tablet:id,key:pin})});
  assert.equal((await pair(old)).status,403);
  assert.equal((await pair(renewed)).status,303);
  await dialog.locator('.pair-state.done').waitFor();
  await dialog.waitForSelector('.pair-dialog',{state:'detached'});
  await click(b,'Aktualisieren');
  await b.locator('.tablet-row .verified').waitFor();
  const del=async()=>{
    a.once('dialog',d=>d.accept());
    await click(a,'Empfang rechts praxisweit löschen');
  };
  await del();
  await a.getByText(/zwischenzeitlich/).waitFor();
  await a.locator('.tablet-row .verified').waitFor();
  await del();
  await a.getByText(/praxisweit gelöscht/).waitFor();
  const replacement=await add(a,'Empfang rechts');
  assert(replacement!==id);
  await click(b,'Aktualisieren');
  await b.getByText(/bisherige Standardgerät fehlt/).waitFor();
  assert.equal(await b.getByLabel('Standardgerät an diesem Arbeitsplatz').inputValue(),id);
  const attempt=spawn(binary,['--test-datenpflege-link'],{env:second,stdio:['pipe','pipe','pipe']});
  attempt.stdout.on('data',()=>{errors.push('unexpected browser fallback');attempt.kill();});
  children.push(attempt);
  const exited=once(attempt,'exit');
  let error='';
  attempt.stderr.on('data',v=>error+=v);
  attempt.stdin.end('kienzledoku://?kontextId=ctx&oAuthToken=synthetic-token&fhirBasisUrl='+encodeURIComponent(target)+'&aktion=datenpflege');
  const [code]=await exited;
  assert(code!==0 && error.includes('gelöscht') && !error.includes('synthetic-token'));
  assert(!fs.existsSync(path.join(tmp,'datenpflege.key')));
  await a.click('#close');await b.click('#close');
  assert.deepEqual(errors,[]);
  console.log('OK · 403 notice and retry, real PHP 1.1, two workstations, shared directory, local default, restricted T2med dialog, QR renewal, stale deletion, replaced number blocked');
}
run().catch(e=>{console.error(e.message);process.exitCode=1;}).finally(async()=>{
  if(browser)await browser.close();
  if(front)front.close();
  for(const child of children)if(child.exitCode===null)child.kill();
  fs.rmSync(tmp,{recursive:true,force:true});
});
