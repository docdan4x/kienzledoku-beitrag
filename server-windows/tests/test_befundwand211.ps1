# Test both service checks without invoking WSL or waiting for the real timeout.
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
$engine=Join-Path $root 'windows/Engine.ps1'
$scriptFile=Join-Path $root 'windows/Service.ps1'
$service=Get-Content $scriptFile -Raw
if($service.IndexOf('Assert-BefundwandServices') -lt 0 -or
   $service.IndexOf('Assert-BefundwandServices') -gt $service.IndexOf('Ready=$true')){throw 'Missing service readiness check'}
function Import-TestFunction([string]$path,[string]$name) {
    $tree=[System.Management.Automation.Language.Parser]::ParseFile($path,[ref]$null,[ref]$null)
    $node=$tree.Find({param($n) $n -is [System.Management.Automation.Language.FunctionDefinitionAst] -and $n.Name -eq $name},$true)
    if(!$node){throw "Missing $name"}
    [scriptblock]::Create($node.Extent.Text)
}
. (Import-TestFunction $engine 'Assert-BefundwandServices')
Set-StrictMode -Version 2
$script:Cfg=[pscustomobject]@{ModulePorts=@(8445)}
$script:calls=@()
$script:failed=''
$script:time=[datetime]'2026-01-01'
function Get-Date { $script:time }
function Start-Sleep { throw 'Unexpected delay' }
function Wsl([string[]]$Arguments){
    if($Arguments.Count -ne 4 -or ($Arguments[0..2] -join ' ') -ne 'systemctl is-active --quiet'){throw 'Incorrect systemd check'}
    $script:calls+=$Arguments[-1]
    if($Arguments[-1] -eq $script:failed){
        $script:time=$script:time.AddSeconds(121)
        throw 'inactive'
    }
}
Assert-BefundwandServices
$script:Cfg | Add-Member -NotePropertyName BefundwandPrivateApache -NotePropertyValue $false
Assert-BefundwandServices
$script:Cfg.BefundwandPrivateApache=$true
$script:Cfg.ModulePorts=@(8443)
Assert-BefundwandServices
if($script:calls.Count){throw 'Kept legacy or disabled service was checked'}
$script:Cfg.ModulePorts=@(8445)
Assert-BefundwandServices
if(($script:calls -join ',') -ne 'kienzledoku-befundwand.service,kienzledoku-befundwand-apache.service'){throw 'Both services must be active'}
foreach($unit in @($script:calls)){
    $script:failed=$unit
    try{Assert-BefundwandServices;throw 'Inactive service accepted'}
    catch{if(!$_.Exception.Message.Contains($unit)){throw}}
}
Write-Output 'PASS Befundwand 1.6.4 backend, Apache, individual failures, kept 1.6.3 and disabled role'
