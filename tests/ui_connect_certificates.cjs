// Run only with an isolated "go test -c" binary. No external servers.
const {chromium}=require('playwright');
const {spawn,execFileSync}=require('node:child_process');
const fs=require('node:fs');
const path=require('node:path');
const os=require('node:os');
const {once}=require('node:events');
const https=require('node:https');
const assert=require('node:assert/strict');
const binary=process.env.KD_TEST_CONNECT20;
const dir=fs.mkdtempSync(path.join(os.tmpdir(),'connect-ui-'));
const env={...process.env,KD_TEST_SYSTEM_FILE:path.join(dir,'system.toml'),KIENZLEDOKU_CONFIG_DIR:dir};
const servers=[];
let app,browser;
async function endpoint(handler){
  const server=https.createServer({
    cert:fs.readFileSync(path.join(__dirname,'fixtures/localhost-cert.pem')),
    key:fs.readFileSync(path.join(__dirname,'fixtures/localhost-key.pem'))
  },handler||(()=>{throw Error('Certificate inspection must not send HTTP');}));
  servers.push(server);
  server.listen(0,'127.0.0.1');
  await once(server,'listening');
  return server;
}
let devices=[{number:1,tablet:'pad-a',label:'Empfang links',revision:'a',paired:true}];
let deletes=0, ticket='', challenges=0, launches=0;
function directoryRequest(req,res){
  assert.equal(req.method,'POST');
  assert.equal(req.headers['x-kienzledoku-connect'],'datenpflege/1.1');
  for(const key of ['origin','cookie','authorization','x-api-key','sec-fetch-site'])assert.equal(req.headers[key],undefined);
  let raw='';
  req.on('data',part=>raw+=part);
  req.on('end',()=>{
    const data=JSON.parse(raw);
    assert(!('workstation' in data));
    const send=(extra={},code=200)=>{
      res.writeHead(code,{'Content-Type':'application/json'});
      res.end(JSON.stringify({ok:code<400,...extra}));
    };
    if(req.url==='/launch.php'){
      assert.equal(data.tablet,'pad-b');
      launches++;
      return send({},201);
    }
    for(const key of ['kontextId','oAuthToken','fhirBasisUrl'])assert(!(key in data));
    if(req.url==='/devices.php'){
      if(data.action==='list')return send({devices});
      if(data.action==='add'){
        assert.deepEqual(data,{action:'add',label:'Empfang rechts'});
        devices.push({number:2,tablet:'pad-b',label:data.label,revision:'b',paired:false});
        return send({device:devices[1]});
      }
      assert.equal(data.action,'delete');
      assert.equal(data.tablet,'pad-b');
      assert.equal(data.confirm,true);
      assert.equal(data.revision,devices[1].revision);
      deletes++;
      if(deletes===1){devices[1].revision='new';return send({code:'STALE'},409);}
      if(deletes===2)return send({code:'BUSY'},409);
      devices.pop();
      return send();
    }
    assert.equal(req.url,'/pairing.php');
    assert.equal(data.tablet,'pad-b');
    if(data.action!=='start' && !(data.action==='status'&&!data.ticket))assert.equal(data.ticket,ticket);
    if(data.action==='cancel'){ticket='';return send({paired:false,stale:true});}
    if(data.action==='status')return send({paired:devices[1].paired});
    assert(['start','renew'].includes(data.action));
    challenges++;
    ticket=String(challenges).padStart(32,'a');
    send({paired:false,ticket,pin:String(123450+challenges),expires:Math.floor(Date.now()/1000)+3600});
  });
}
async function testDirectory(page,panel,ws,service,address){
  const $=s=>page.locator(s);
  const primary=panel.getByLabel('Standardgerät an diesem Arbeitsplatz');
  const row=panel.locator('.tablet-row').filter({hasText:'Empfang rechts'});
  const dataFile=()=>fs.readFileSync(env.KD_TEST_SYSTEM_FILE,'utf8');
  const before=dataFile();
  assert(!before.includes('datenpflege.key')&&!before.includes('workstation ='));
  const api=[];
  page.on('response',async r=>{
    if(r.url().endsWith('/api/pairing'))api.push(await r.text());
  });
  const click=name=>panel.getByRole('button',{name}).click();
  await click('iPad hinzufügen');
  await page.getByLabel('Name des iPads').fill('Empfang rechts');
  await page.getByRole('button',{name:'Anlegen und koppeln'}).click();
  await page.getByText('123 451').waitFor();
  assert.equal(await $('.pair-url').innerText(),address+'/pair.php?tablet=pad-b');
  await $('.pair-qr').evaluate(img=>img.decode());
  await page.getByRole('button',{name:'Neuen Code erzeugen'}).click();
  await page.getByText('123 452').waitFor();
  await page.keyboard.press('Escape');
  await $('.pair-dialog').waitFor({state:'detached'});
  assert.equal(ticket,'');
  assert.equal(dataFile(),before);
  await row.getByRole('button',{name:'iPad koppeln'}).click();
  await page.getByText('123 453').waitFor();
  devices[1].paired=true;
  devices[1].revision='paired';
  await page.getByText('iPad gekoppelt',{exact:true}).waitFor();
  await $('.pair-dialog button.quiet').click();
  await row.locator('.verified').waitFor();
  assert(api.length>=4 && api.every(v=>!v.includes('"ticket"')&&!v.includes('aaaaaaaaaaaaaaaaaaaa')));
  await primary.selectOption('pad-b');
  await $('#save').click();
  await page.getByText('Systemweit gespeichert.').waitFor();
  await row.waitFor();
  assert.equal(await primary.inputValue(),'pad-b');
  assert(dataFile().includes('default_tablet') && !dataFile().includes('Empfang rechts'));
  assert(await service('Datenpflege').isChecked());
  assert(await ws('Datenpflege').isChecked());
  await ws('Datenpflege').uncheck();
  assert.equal(await panel.locator('.tablet-row').count(),0);
  await ws('Datenpflege').check();
  await row.waitFor();
  assert.equal(await primary.inputValue(),'pad-b');
  await $('#discard').click();
  await $('#save:disabled').waitFor();
  await row.waitFor();
  assert.equal(await panel.evaluate(el=>el.scrollWidth>el.clientWidth),false);
  if(process.env.CONNECT_DP_SCREENSHOT){
    await page.setViewportSize({width:1080,height:1600});
    await panel.locator('.practice-devices').screenshot({path:process.env.CONNECT_DP_SCREENSHOT});
  }
  const remove=async ok=>{
    page.once('dialog',d=>{
      assert.match(d.message(),/Empfang rechts.*gesamte Praxis/);
      return ok?d.accept():d.dismiss();
    });
    await row.getByRole('button',{name:/praxisweit löschen/}).click();
  };
  await remove(false);assert.equal(deletes,0);
  await remove(true);await panel.getByText(/zwischenzeitlich/).waitFor();
  await remove(true);await panel.getByText(/gerade verwendet/).waitFor();
  await remove(true);await panel.getByText(/praxisweit gelöscht/).waitFor();
  assert.equal(deletes,3);assert.equal(await row.count(),0);
  assert.equal(await primary.inputValue(),'pad-b');
  await panel.getByText(/bisherige Standardgerät fehlt/).waitFor();
  assert.equal(launches,0);
}


async function run(){
  assert.equal(execFileSync(binary,['--config-path'],{env,encoding:'utf8'}).trim(),env.KD_TEST_SYSTEM_FILE);
  const fhir=await endpoint(),cdn=await endpoint(),sumup=await endpoint();
  const dp=await endpoint(directoryRequest);
  app=spawn(binary,['--settings-headless'],{env,stdio:['ignore','pipe','inherit']});
  let first='';
  for await (const chunk of app.stdout){first+=chunk.toString();if(first.includes('/#'))break;}
  const url=first.match(/http:\/\/127\.0\.0\.1:\d+\/#\S+/)[0];
  browser=await chromium.launch({executablePath:process.env.CHROME_BIN||undefined,headless:true,args:['--disable-background-networking']});
  const page=await browser.newPage({viewport:{width:1150,height:910},locale:'de-DE'});
  const errors=[];
  page.on('pageerror',err=>errors.push(err.message));
  page.setDefaultTimeout(5000);
  await page.goto(url);
  const $=selector=>page.locator(selector);
  const logo=$('.brand img');
  await logo.evaluate(img=>img.decode());
  assert.equal(await logo.getAttribute('src'),'/connect.svg');
  assert.equal(await $('link[rel="icon"]').getAttribute('href'),'/connect.svg');
  assert.equal((await logo.boundingBox()).width,38);
  await $('#target').fill('https://127.0.0.1:'+fhir.address().port+'/aps/fhir/api/r4');
  await $('#port').fill(String(cdn.address().port));
  await $('#check').click();
  await $('#pair button').waitFor();
  assert.equal(await $('.report .hash').count(),2);
  assert(!fs.existsSync(env.KD_TEST_SYSTEM_FILE));
  if(process.env.CONNECT_SCREENSHOT)await page.screenshot({path:process.env.CONNECT_SCREENSHOT});
  await $('#pair button').click();
  await page.locator('#pin-count',{hasText:'2'}).waitFor();
  await $('[aria-controls="panel-sumup"]').click();
  const ws=name=>page.getByLabel(name+' · An diesem Arbeitsplatz verwenden');
  const service=name=>page.getByLabel(name+' · Dienst auf diesem Rechner freigeben');
  await ws('SumUp').check();
  await service('SumUp').check();
  await $('#panel-sumup input[type=url]').fill('https://127.0.0.1:'+sumup.address().port);
  await page.getByRole('button',{name:'Diensteinrichtung prüfen'}).click();
  await $('#message').getByText(/Dienstrolle eingerichtet/).waitFor();
  await $('#panel-sumup').getByRole('button',{name:'Verbindung prüfen'}).click();
  await page.getByRole('heading',{name:/SumUp · /}).waitFor();
  await $('.report .approve').click();
  await page.locator('#pin-count',{hasText:'3'}).waitFor();
  await require('node:util').promisify(require('node:child_process').execFile)(binary,['--test','sumup'],{env});
  execFileSync('openssl',['req','-new','-newkey','rsa:2048','-x509','-days','1','-nodes','-subj','/CN=changed.invalid','-out','leaf.pem','-keyout','leaf.key'],{cwd:dir,stdio:'ignore'});
  fhir.setSecureContext({key:fs.readFileSync(path.join(dir,'leaf.key')),cert:fs.readFileSync(path.join(dir,'leaf.pem'))});
  await $('#check').click();
  await $('.hash.old').waitFor();
  assert.equal(await $('#pair button').count(),0);
  assert.equal(await $('.report .hash').count(),3);
  assert.equal(await $('.report .blocked').count(),1);
  await page.setViewportSize({width:370,height:750});
  assert.equal((await logo.boundingBox()).width,32);
  assert.equal(await $('#review').evaluate(el=>el.scrollWidth>el.clientWidth),false);
  await $('.report .approve').click();
  await $('#review').waitFor({state:'hidden'});
  await $('#pins summary').first().click();
  page.once('dialog',d=>d.accept());
  await $('#pins button.danger').first().click();
  await page.locator('#pin-count',{hasText:'2'}).waitFor();
  await $('[aria-controls="panel-datenpflege"]').click();
  await ws('Datenpflege').check();
  const panel=$('#panel-datenpflege');
  const address='https://127.0.0.1:'+dp.address().port;
  await panel.getByLabel('Serveradresse').fill(address);
  assert.equal(await panel.getByLabel('Arbeitsplatzkennung').count(),0);
  await service('Datenpflege').check();
  await panel.getByRole('button',{name:'Verbindung prüfen'}).click();
  await page.getByRole('heading',{name:/Datenpflege · /}).waitFor();
  await $('.report .approve').click();
  await $('#review').waitFor({state:'hidden'});
  await testDirectory(page,panel,ws,service,address);
  await $('#close').click();
  await page.getByText('Sitzung beendet.',{exact:false}).waitFor();
  assert.deepEqual(errors,[]);
  console.log('OK · headless UI, FHIR/CDN pair, SumUp server, rotation, mobile, revoke, Datenpflege devices and close');
}
run().catch(e=>{console.error(e.message);process.exitCode=1;}).finally(async()=>{
  if(browser)await browser.close();
  if(app)app.kill();
  for(const s of servers)s.close();
  fs.rmSync(dir,{recursive:true,force:true});
});
