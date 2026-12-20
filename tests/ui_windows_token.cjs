// Exercise the actual Record settings page. No real Commander or user secrets.
const { chromium } = require('playwright');
const { spawn } = require('node:child_process');
const readline = require('node:readline');
const assert = require('node:assert/strict');
const { once } = require('node:events');
const mock = `
import os,tempfile,sys
from unittest.mock import Mock
sys.path.insert(0,os.environ.get('KIENZLEDOKU_TEST_SOURCE_ROOT',os.getcwd()))
import kienzledoku_settings as app
with tempfile.TemporaryDirectory() as d:
    os.environ['KIENZLEDOKU_CONFIG_DIR']=d
    app.config.load=app.config.defaults
    stored=['original-test-token']
    app.config.store_commander_token=lambda value:stored.__setitem__(0,value)
    def client(block,token_override=None):
        def profiles():
            if (token_override or stored[0])!='draft-test-token':
                raise ValueError('401')
            return ['stub']
        return Mock(profiles=profiles)
    app.configured_client=client
    app.run_settings(no_browser=True)
`;
(async()=>{
  const child=spawn(process.argv[2]||'python3.12',['-u','-c',mock],{stdio:['ignore','pipe','inherit']});
  let browser;
  try {
    const [url]=await once(readline.createInterface({input:child.stdout}),'line');
    browser=await chromium.launch({channel:'chrome',headless:true});
    const page=await browser.newPage();
    page.setDefaultTimeout(5000);
    const errors=[];
    page.on('pageerror',err=>errors.push(err.message));
    await page.goto(url);
    const token=page.locator('input[name=commander_token]');
    const act=async action=>{
      const old=await page.locator('form').elementHandle();
      await page.locator('button[value="'+action+'"]').click();
      await page.waitForFunction(form=>!form.isConnected,old);
      assert(!/original-test-token|draft-test-token/.test(await page.content()));
    };
    await act('check');
    assert.match(await page.locator('.notice').innerText(),/401/);
    await token.fill('draft-test-token');
    await act('check');
    assert.match(await page.locator('.notice').innerText(),/Commander: OK/);
    assert.equal(await token.inputValue(),'draft-test-token');
    await act('devices');
    assert.equal(await token.inputValue(),'draft-test-token');
    await page.locator('input[name="commander.url"]').fill('http://127.0.0.1:8123');
    assert.equal(await token.inputValue(),'');
    await act('check');
    assert.match(await page.locator('.notice').innerText(),/401/);
    await token.fill('draft-test-token');
    await page.locator('input[name="connection.target"]').fill('invalid');
    await act('save');
    assert.match(await page.locator('.notice').innerText(),/Nicht gespeichert/);
    assert.equal(await token.inputValue(),'draft-test-token');
    await act('save');
    assert.match(await page.locator('.notice').innerText(),/Gespeichert/);
    assert.equal(await token.inputValue(),'');
    await act('check');
    assert.match(await page.locator('.notice').innerText(),/Commander: OK/);
    assert.equal(await token.inputValue(),'');
    assert.deepEqual(errors,[]);
    console.log('PASS Token retained on check, devices, validation failure. Cleared on address change and successful save.');
  }finally{if(browser)await browser.close();child.kill();}
})().catch(err=>{console.error(err);process.exitCode=1;});
