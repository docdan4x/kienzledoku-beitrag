# Extract and run the actual WSL launch and service-account settings without starting WSL.
param([string]$Server=(Split-Path -Parent $PSScriptRoot))
$ErrorActionPreference='Stop'
Set-StrictMode -Version 2
. (Join-Path $Server 'windows/SetupProgress.ps1')
Import-Module (Join-Path $Server 'windows/Core.psm1') -Force -DisableNameChecking
$tree=[Management.Automation.Language.Parser]::ParseFile((Join-Path $Server 'windows/Engine.ps1'),[ref]$null,[ref]$null)
foreach($fn in $tree.FindAll({param($n)$n -is [Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -in @('Start-KdWslCommander','Ensure-Wsl')},$true)){
    $code=$fn.Extent.Text
    if($fn.Name -eq 'Ensure-Wsl'){
        $first=$code.IndexOf('if($Action -eq ''Service'' -and !$script:Cfg.Commander)')
        $end=$code.IndexOf('if ($old -ne $new)')
        $code='function Test-NetworkText($old){'+$code.Substring($first,$end-$first)+'return $new}'
    }
    . ([scriptblock]::Create($code))
}
function Wsl([string[]]$Arguments){$script:cmd=$Arguments -join ' '}
$Action='Service'
$script:Cfg=[pscustomobject]@{Commander=$true;ModulePorts=@();WslRamGiB=24;DirectCommanderAddress='192.0.2.7'}
$addr=$script:Cfg.DirectCommanderAddress
$before=Get-KdSettingsHash $script:Cfg 'test'
Start-KdWslCommander
$local='python3 /opt/kienzledoku-server/installer/control.py start'
if($script:cmd -ne "$local --wsl-lan $addr"){throw 'Missing IP at boot'}
$old=@'
[wsl2]
memory=16GB
networkingMode=nat
[experimental]
hostAddressLoopback=false
'@
$next=Test-NetworkText $old
foreach($setting in 'networkingMode=mirrored','hostAddressLoopback=true','memory=24GB'){
    if($next -notmatch $setting -or ([regex]::Matches((Test-NetworkText $next),$setting)).Count -ne 1){throw "Missing or duplicate WSL setting $setting"}
}
if($next -match 'networkingMode=nat|hostAddressLoopback=false'){throw 'Conflicting WSL setting'}
$script:Cfg.DirectCommanderAddress='192.0.2.8'
if($before -eq (Get-KdSettingsHash $script:Cfg 'test')){throw 'Address change not detected'}
$script:Cfg.DirectCommanderAddress=''
Start-KdWslCommander
if($script:cmd -ne $local -or (Test-NetworkText $old) -match 'mirrored'){throw 'Local setting exposed'}
$script:Cfg.ModulePorts=@(8443)
if((Test-NetworkText $old) -notmatch 'networkingMode=mirrored'){throw 'Missing module networking'}
'PASS WSL launch, address change, mirrored settings, loopback and retained modules'
