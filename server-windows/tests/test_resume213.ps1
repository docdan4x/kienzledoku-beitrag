param([string]$Server=(Split-Path -Parent $PSScriptRoot))
$ErrorActionPreference='Stop'
Import-Module (Join-Path $Server 'windows/Core.psm1') -Force -DisableNameChecking
foreach($file in 'SetupProgress','CommanderNetwork','ModuleFirewall'){
    . (Join-Path $Server "windows/$file.ps1")
}
$dir=Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$null=New-Item $dir -ItemType Directory
try{
    $one=[pscustomobject]@{Version='2.1.3';Services=@{datenpflege=@{a=1;b=@('c')};ocr=@{}};NetworkAddress='a'}
    $two='{"Services":{"ocr":{},"datenpflege":{"b":["c"],"a":1}},"Version":"2.1.3","NetworkAddress":"b"}' | ConvertFrom-Json
    $key=Get-KdSettingsHash $one 'pack'
    if($key -ne (Get-KdSettingsHash $two 'pack')){throw 'Wrong signature after JSON roundtrip'}
    $file=Join-Path $dir stamp.json
    Save-KdCompleted $file $key 'sid' 'stamp'
    if(!(Test-KdCompleted $file $key 'sid' 'stamp')){throw 'Verified marker rejected'}
    $two.Services.datenpflege.b=@('d')
    if((Test-KdCompleted $file (Get-KdSettingsHash $two 'pack') 'sid' 'stamp') -or
       (Test-KdCompleted $file $key 'sid' 'changed') -or (Test-KdCompleted $file $key 'other' 'stamp') -or
       (Test-KdCompleted $file (Get-KdSettingsHash $one 'updated') 'sid' 'stamp')){throw 'Stale marker accepted'}
    if(Test-Path (Join-Path $Server 'suite.tar.gz')){
        $ui='{"role_actions":{"services":{}},"service_pins":[],"services":[],"module_secrets":{}}'|ConvertFrom-Json
        $digest=Get-KdServiceKey $one $Server $ui
        $ui.role_actions.services=[pscustomobject]@{ocr='keep'}
        if($digest -ne (Get-KdServiceKey $one $Server $ui)){throw 'Keep changed signature'}
        $ui.role_actions.services.ocr='remove'
        if($digest -eq (Get-KdServiceKey $one $Server $ui)){throw 'Removal skipped'}
    }
    $ports='{"ModulePorts":[9544],"Services":{"datenpflege":{"publicUrl":"https://dp:9544"}}}'|ConvertFrom-Json
    Initialize-KdServicePorts $ports $null
    if(9544 -notin $script:KdPorts){throw 'DP port'}
    $ports.Services.datenpflege.publicUrl='https://dp:8185'
    try{Initialize-KdServicePorts $ports $null;throw 'Conflict accepted'}catch{if($_.Exception.Message -notlike 'Datenpflege-Port*'){throw}}
    function Invoke-KdNetsh { '  192.0.2.3     8185    127.0.0.1    8185'; '192.0.2.4 8185 other 80' }
    foreach($row in @(@('192.0.2.3','local'),@('192.0.2.4','foreign'),@('192.0.2.5','none'))){
        if((Get-KdForward $row[0]) -ne $row[1]){throw 'Wrong portproxy mapping'}
    }
    function Start-Sleep {param($Milliseconds)}
    $script:listens=0;$script:http=0
    function Get-NetIPAddress { $true }
    function Test-KdListener { $script:listens++;return $script:listens -gt 1 }
    function Get-KdHttpStatus {
        $script:http++
        if($script:http -eq 1){throw 'ConnectFailure'}
        return [pscustomobject]@{name='kienzledoku-commander';asr_ready=$true;last_error=''}
    }
    Assert-KdCommander '192.0.2.3' 'synthetic-only' 'full' $dir 3
    $trace=Read-Json (Join-Path $dir 'commander-LAN.json')
    if($trace.Result -ne 'ok' -or $trace.Attempts -ne 2 -or !$trace.Listener -or !$trace.Http){throw 'Transient failure'}
    function Get-KdHttpStatus {throw 'STOP HTTP 401'}
    try{Assert-KdCommander '192.0.2.3' 'synthetic-only' 'full' $dir 3;throw '401 accepted'}catch{if($_.Exception.Message -notlike '*HTTP 401*'){throw}}
    $trace=Read-Json (Join-Path $dir 'commander-LAN.json')
    if($trace.Attempts -ne 1 -or $trace.Code -ne 'HTTP 401' -or ($trace|ConvertTo-Json) -match 'synthetic-only|192\.0'){throw '401 retry or trace'}
    $r=[pscustomobject]@{name='kienzledoku-commander';last_error='';asr_ready=$false;asr_on_demand=$false}
    Test-KdCommanderStatus $r 'llm'
    try{Test-KdCommanderStatus $r 'full';throw 'ASR unavailable accepted'}catch{if($_.Exception.Message -notlike 'Spracherkennung*'){throw}}
    $r.asr_on_demand=$true
    Test-KdCommanderStatus $r 'full'
    'OK 2.1.3'
}finally{Remove-Item -LiteralPath $dir -Recurse -Force}
