# Windows 2.1.5: run the admin and network functions together against fake Windows APIs.
param([string]$Package='')
$ErrorActionPreference='Stop'
$root=Split-Path -Parent $PSScriptRoot
$admin=Join-Path (Split-Path -Parent $root) 'windows/Admin.ps1'
if($Package){$root=Join-Path $Package 'server';$admin=Join-Path $Package 'Admin.ps1'}
Import-Module "$root/windows/Core.psm1" -DisableNameChecking -Force
. "$root/windows/CommanderNetwork.ps1"
. "$root/windows/SetupProgress.ps1"
foreach($file in $admin,"$root/windows/Engine.ps1"){
    $ast=[Management.Automation.Language.Parser]::ParseFile($file,[ref]$null,[ref]$null)
    foreach($fn in $ast.FindAll({param($n)$n -is [Management.Automation.Language.FunctionDefinitionAst] -and
                              $n.Name -in @('Finish-KdNetwork','Set-KdStage','Set-ServerNetwork')},$true)){
        . ([scriptblock]::Create($fn.Extent.Text.Replace('\','/')))
    }
}
function Check($ok,$msg){if(!$ok){throw "Case $case - $msg"}}
function Start-Sleep {param($Milliseconds) $script:waits++;if($script:waits -gt 7){throw 'TimedOut'}}
function Get-NetIPAddress {param($AddressFamily,$IPAddress) $IPAddress -eq $testIP -and !($case -eq 'moved' -and $script:requests -gt 0)}
function Get-NetTCPConnection {param($State)
    if($case -eq 'no-cim'){throw 'CIM unavailable'}
    [pscustomobject]@{LocalAddress='127.0.0.1';LocalPort=8185}
    if($script:visible){[pscustomobject]@{LocalAddress=$testIP;LocalPort=8185}}
}
function Is-Admin {$true}
function Start-Service($name){Check ($name -eq 'iphlpsvc') 'unexpected service'}
function Log($message){}
function icacls.exe {$script:LASTEXITCODE=0}
function Invoke-KdNetsh($Arguments,[switch]$Capture){
    Check ($Arguments[3] -eq 'v4tov4') 'unexpected tool'
    switch($Arguments[2]){
        'show'{return $script:forward}
        'delete'{
            Check ($script:forward -eq $mapping) 'deleted foreign binding'
            $script:deleted++;$script:forward='';$script:visible=$false
        }
        'add'{
            Check (!$script:forward -and ($Arguments -contains ('listenaddress='+$testIP)) -and
               ($Arguments -contains 'connectaddress=127.0.0.1') -and ($Arguments -contains 'listenport=8185') -and
               ($Arguments -contains 'connectport=8185')) 'conflict or widened scope'
            if($case -eq 'failed-add' -and $script:deleted){throw 'Add failed'}
            $script:added++;$script:forward=$mapping;$script:visible=$case -ne 'new-stale' -or $script:deleted -gt 0
        }
        default{throw 'Unexpected operation'}
    }
}
function Get-NetFirewallRule {param($Name,$PolicyStore) $script:rule}
function Set-NetFirewallRule {
    Check ($settings.LocalAddress -eq $testIP -and $settings.LocalPort -eq 8185 -and $settings.RemoteAddress -eq 'LocalSubnet') 'firewall scope'
}
function New-NetFirewallRule {Set-NetFirewallRule; $script:rule=$ownedRule}
function Remove-NetFirewallRule {$script:rule=$null}
function Get-KdHttpStatus($ip,$secret){
    Check ($secret -eq 'synthetic-only') 'token'
    if($ip -eq '127.0.0.1'){
        $script:localCalls++
        if($case -eq 'lost-local' -and $script:localCalls -gt 1){throw 'ConnectFailure'}
    }else{
        Check ($ip -eq $testIP) 'unexpected address'
        $script:requests++
        if($case -eq 'direct-failed'){throw 'ConnectionRefused'}
        if($case -eq 'auth'){throw 'STOP HTTP 401'}
        if($case -eq 'foreign-at-repair'){$script:forward="$testIP 8185 foreign 80";throw 'ConnectFailure'}
        if($case -eq 'wrong-service'){return [pscustomobject]@{name='other'}}
        if($case -eq 'transient' -and $script:requests -lt 3){throw 'ConnectionRefused'}
        if($case -in @('permanent','lost-local','moved') -or
           ($case -in @('stale','new-stale','failed-add') -and !$script:deleted)){throw 'ConnectFailure, ConnectionRefused'}
    }
    [pscustomobject]@{name='kienzledoku-commander';asr_ready=$true;last_error=''}
}
function Network($action,$file){
    if($case -like 'direct-*'){throw 'Unexpected Windows forwarding'}
    $original=$script:Cfg
    try{
        $script:Cfg=Read-Json $file
        Set-ServerNetwork
    }finally{$script:Cfg=$original}
}
$dir=Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString())
$testIP='192.0.2.10';$mapping="$testIP 8185 127.0.0.1 8185"
$ownedRule=[pscustomobject]@{Name='kienzledoku-server-8185';DisplayName='kienzledoku Server (8185)';Enabled='True';Direction='Inbound';Profile='Any';Action='Allow'}
$caller=[pscustomobject]@{Value='fake'};$OwnerSid='fake';$key='fake-key'
try{
    foreach($case in 'stale','hidden','no-cim','new-stale','healthy','transient','permanent','auth','wrong-service','lost-local','moved','foreign-at-repair','foreign','wildcard','failed-add','direct-ok','direct-failed'){
        $base="$dir/$case";$reply="$base/output";$save="$base/Config/service.json";$marker="$base/Config/setup-completed.json"
        $script:Cfg=[pscustomobject]@{Commander=$true;NetworkMode='lan';NetworkAddress=$testIP;ServerRole='full'}
        $script:completed=@('windows','service','firewall');$script:forward=$mapping;$script:rule=$ownedRule
        $script:visible=$case -eq 'healthy';$script:deleted=0;$script:added=0;$script:requests=0;$script:localCalls=0;$script:waits=0
        if($case -like 'direct-*'){
            $script:Cfg|Add-Member -NotePropertyName DirectCommanderAddress -NotePropertyValue $testIP
        }
        Write-Json $save $script:Cfg
        [IO.File]::WriteAllText("$base/Config/client.token",'synthetic-only')
        if($case -like 'direct-*' -or $case -eq 'new-stale'){$script:forward='';$script:rule=$null}
        else{Write-Json "$base/Config/network-owned.json" @{Address=$testIP;Port=8185}}
        if($case -eq 'foreign'){$script:forward="$testIP 8185 other 80"}
        if($case -eq 'wildcard'){$script:forward="0.0.0.0 8185 127.0.0.1 8185"}
        if($case -like 'direct-*'){Save-KdCompleted $marker $key $OwnerSid (Get-FileHash $save).Hash}
        $failure=''
        try{Finish-KdNetwork}catch{$failure=$_.Exception.Message}
        Check (Test-KdCompleted $marker $key $OwnerSid (Get-FileHash $save).Hash) "missing resume marker $failure"
        if($case -in @('foreign','wildcard')){
            Check ($failure -and !$script:requests -and !$script:deleted -and !$script:added) 'foreign mapping touched'
            continue
        }
        $trace=Read-Json "$base/Logs/commander-LAN.json"
        Check (!(($trace|ConvertTo-Json) -match 'synthetic-only|192\.0')) 'trace contains raw data'
        if($case -like 'direct-*'){
            Check ($trace.Mode -eq 'mirrored' -and !$script:deleted -and !$script:added -and $trace.Repair -eq 'none') 'Windows forwarding used for direct binding'
            if($case -eq 'direct-failed'){
                Check ($failure -like '*direkte WSL*' -and $trace.Result -eq 'failed' -and 'network' -notin $script:completed) 'Direct LAN failure hidden'
                $case='direct-retry';$script:waits=0
                Finish-KdNetwork
            }else{Check (!$failure -and $trace.Http) 'Direct LAN did not respond'}
            Check ('network' -in $script:completed -and !(Test-Path "$base/Config/network-owned.json")) 'Unexpected proxy on retry'
            continue
        }
        if($case -in @('stale','new-stale','healthy','hidden','no-cim','transient')){
            Check (!$failure -and $trace.Result -eq 'ok' -and $trace.Http -and 'network' -in $script:completed) "not finished $failure"
            if($case -in @('stale','new-stale')){
                Check ($script:deleted -eq 1 -and $trace.Repair -eq 'rebuilt' -and $script:requests -eq 4 -and $script:localCalls -eq 2) 'incorrect repair'
                Check ($script:added -eq (1+[int]($case -eq 'new-stale'))) 'failed re-add'
            }else{Check (!$script:deleted -and !$script:added) 'unnecessary mutation'}
        }else{
            Check ($failure -and $trace.Result -eq 'failed' -and 'network' -notin $script:completed) 'failure ignored'
            if($case -in @('auth','wrong-service','moved')){Check ($script:requests -eq 1) 'unexpected request'}
            if($case -in @('permanent','failed-add')){
                Check ($script:deleted -eq 1 -and $script:added -le 1) 'repeated repair'
                $case='retry';$script:waits=0
                Finish-KdNetwork
                Check ('network' -in $script:completed -and $script:deleted -eq 1) 'retry failed'
            }else{Check (!$script:deleted -and !$script:added) 'unsafe repair'}
        }
    }
    'PASS 17 isolated network cases including rollback, retry and real admin result handling'
}finally{if(Test-Path $dir){Remove-Item -LiteralPath $dir -Recurse -Force}}

