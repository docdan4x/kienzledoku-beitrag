$ErrorActionPreference='Stop'
$root=(Get-ItemProperty 'HKLM:\SOFTWARE\KienzleDoku\Server').Root
if($root -notmatch '^[A-Za-z]:\\kienzledoku$'){throw 'Unbekannter Dienstpfad.'}
Stop-Service KienzleDoku
Set-Service KienzleDoku -StartupType Disabled
$net=Join-Path $root 'Config\network-owned.json'
Import-Module (Join-Path $PSScriptRoot 'Core.psm1') -Force
. (Join-Path $PSScriptRoot 'CommanderNetwork.ps1')
if(Test-Path -LiteralPath $net){
    $legacy=Get-KdLegacyBinding $net ''
    Remove-KdLegacyBinding $legacy
    Remove-Item -LiteralPath $net -Force
}
. (Join-Path $PSScriptRoot 'ModuleFirewall.ps1')
$configFile=Join-Path $root 'Config\service.json'
if(Test-Path -LiteralPath $configFile){
    $config=Get-Content -LiteralPath $configFile -Raw -Encoding UTF8|ConvertFrom-Json
    Initialize-KdServicePorts $null $config
    $plan=New-KdFirewallPlan -Ports @() -PreviousPorts @(Get-KdFirewallPorts $config) -Address ''
    Set-KdModuleFirewall $plan -Retire
    Assert-KdModuleFirewall $plan
}
