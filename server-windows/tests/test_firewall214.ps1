# Windows 2.1.4. No actual NetSecurity commands are used.
param([string]$ModulePath=(Join-Path (Split-Path $PSScriptRoot -Parent) 'windows/ModuleFirewall.ps1'))
. (Join-Path $PSScriptRoot 'test_module_firewall212.ps1') -ModulePath $ModulePath -LoadMocksOnly
$ports=@(8443,8444,8445,8446)
Reset-Case
Install-Test $ports
$script:calls=@()
foreach($positive in @('Enforced','Full',1,@('Enforced','ProfileInactive'),@('ProfileInactive','Enforced'),
        'ProfileInactive, Enforced','Enforced, ProfileInactive',@('InactiveProfile','Full'),@(1,5),@(5,1),@('Enforced','Enforced'))){
    foreach($p in $ports){$script:win["KienzleDoku-WSL-$p"].EnforcementStatus=$positive}
    Assert-KdModuleFirewall $script:applied -Seconds 0
    Check ($script:KdFirewallChecks.Count -eq 8) 'Missing host/HV result'
    Check (!($script:KdFirewallChecks.Values|Where-Object {$_.result -ne 'active'})) 'False negative'
}
Check (!$script:calls.Count) 'Validation has modified existing rules'
Write-Output 'PASS Windows 8443-8446, single and combined, numeric CIM, PowerShell and reversed statuses'
foreach($p in $ports){
    $rule=$script:win["KienzleDoku-WSL-$p"]
    foreach($bad in @('ProfileInactive','InactiveProfile',5,'','NotEnforced','Enforced, Unknown','LocalFirewallRulesDisallowed',
            @('Enforced','FirewallOffInProfile'),@('Enforced',16),@('Enforced','DisabledObject'),
            @('Full','Invalid'),@('Enforced','Error'),@('OK'),@('Enforced',''),@('ProfileInactive','ProfileInactive'))){
        $rule.EnforcementStatus=$bad
        Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} "TCP $p .*Get-NetFirewallRule.*Status"
        Check ($script:KdFirewallChecks["Windows-$p"].result -eq 'unconfirmed') 'Missing status error'
    }
    $rule.EnforcementStatus=$null
    Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} 'Unknown'
    $rule.EnforcementStatus=@()
    Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} 'Unknown'
    $rule.PSObject.Properties.Remove('EnforcementStatus')
    Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} 'Unknown'
    $rule|Add-Member -NotePropertyName EnforcementStatus -NotePropertyValue @('ProfileInactive','Enforced')
}
foreach($bad in @('NoApplicablePorts','Enforced','Full',1,'PartiallyEnforced',@('OK','Error'))){
    $script:inactive=$bad
    Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} '8443.*Get-NetFirewallHyperVRule.*Status'
    Check ($script:KdFirewallChecks['Hyper-V-8443'].result -eq 'unconfirmed') 'Missing HV error'
}
$script:inactive=''
$script:win['KienzleDoku-WSL-8443'].EnforcementStatus='ProfileInactive'
$script:wait=0
function Start-Sleep {param($Milliseconds)
    $script:wait++
    $script:win['KienzleDoku-WSL-8443'].EnforcementStatus=@('ProfileInactive','Enforced')
}
Assert-KdModuleFirewall $script:applied -Seconds 2
Check ($script:wait -eq 1) 'Transient profile activation'
Check (($script:KdFirewallChecks['Windows-8443'].states -join ', ') -eq 'ProfileInactive, Enforced') 'Profile trace lost'
Write-Output 'PASS Inactive only, explicit block, extra error, missing state, separate Hyper-V enforcement, delayed profile'
$script:inbound='Block'
function Get-NetFirewallProfile {
    [CmdletBinding()]param([string]$PolicyStore)
    foreach($name in 'Domain','Private','Public'){[pscustomobject]@{Name=$name;Enabled='True';DefaultInboundAction=$script:inbound}}
}
Check (!(Test-KdRestoredFirewall $script:applied)) 'Unreverted openings accepted'
Check (@(Undo-KdModuleFirewall $script:applied).Count -eq 0) 'Undo failed'
Check (Test-KdRestoredFirewall $script:applied) 'Closed rules not confirmed'
$script:inbound='Allow'
Check (!(Test-KdRestoredFirewall $script:applied)) 'Permissive profile was accepted'
$script:inbound='Block'
$script:win['KienzleDoku-WSL-8443']=[pscustomobject]@{Name='KienzleDoku-WSL-8443'}
Check (!(Test-KdRestoredFirewall $script:applied)) 'Rule reappeared during rollback'
Reset-Case
$dp='{"Services":{"datenpflege":{"publicUrl":"https://server:9544"}},"ModulePorts":[9544]}'|ConvertFrom-Json
Initialize-KdServicePorts $dp $null
Install-Test @(9544)
$script:win['KienzleDoku-WSL-9544'].EnforcementStatus=@('ProfileInactive','Enforced')
Assert-KdModuleFirewall $script:applied -Seconds 0
Check ($script:KdFirewallChecks['Windows-9544'].result -eq 'active') 'Custom port missing'
Write-Output 'PASS Verified rule withdrawal, permissive policy, concurrent change, custom Datenpflege port'
