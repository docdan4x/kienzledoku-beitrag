// Real Windows adapter with synthetic settings and hardware, no network or installation.
const {spawnSync} = require('node:child_process');
const assert = require('node:assert/strict');
const root = require('node:path').resolve(__dirname, '../..');
const fixture=spawnSync(process.argv[2]||'/opt/homebrew/bin/python3.12',['-c',`import json, tempfile, os
from unittest.mock import patch
from installer import windows_core as w
import kienzledoku_config as c
with tempfile.TemporaryDirectory() as d, patch.dict(os.environ,LOCALAPPDATA=d,HF_TOKEN='hf_synthetic',HF_HOME=d), patch.object(c,'load',return_value=c.defaults()), patch.object(c,'read_commander_token',return_value=''):
 hw=w.hardware(dict(previous={},installed_models={'9b-q6':1024},hardware=dict(Build=26100,Architecture='AMD64',RamBytes=64*2**30,Gpus=[dict(Index=0,Uuid='GPU-00000000-0000-0000-0000-000000000001',Name='RTX 3090',VramMiB=4096),dict(Index=1,Uuid='GPU-00000000-0000-0000-0000-000000000002',Name='RTX 3090',VramMiB=24576)],Addresses=[dict(IPAddress='10.0.83.50')])) )
 b=w.bootstrap(hw);b['csrf']='synthetic';b['production_key']=True;b['prompt_encoding_repaired']=True
 b['defaults'].update(cache_directory='C:\\\\Models',install_directory='C:\\\\Programs\\\\kienzledoku Server')
 print(json.dumps(b))
`],{cwd:root,encoding:'utf8'});
assert.equal(fixture.status,0,fixture.stderr);module.exports = JSON.parse(fixture.stdout);
