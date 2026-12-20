# Windows patch 2.1.2. In-memory NetSecurity doubles only. No local firewall calls.
param([string]$ModulePath=(Join-Path (Split-Path $PSScriptRoot -Parent) 'windows/ModuleFirewall.ps1'),[switch]$LoadMocksOnly)
$ErrorActionPreference='Stop'
Set-StrictMode -Version 2
. $ModulePath
$ip='10.0.83.147'
$wn='KienzleDoku-WSL-8445'
$hn='KienzleDoku-WSL-HV-8445'

function Reset-Case {
    $script:win=@{};$script:hvRules=@{};$script:calls=@()
    $script:fail='';$script:inactive='';$script:hide='';$script:expectedPrefix=21
    $script:hvRules['WslCore-Allow-Inbound-ICMPv4']=[pscustomobject]@{Name='WslCore-Allow-Inbound-ICMPv4';PolicyStoreSourceType='Local'}
}
function Check([bool]$Value,[string]$Message){ if(!$Value){throw $Message} }
function Denied([string]$Operation){
    if($script:fail -eq $Operation){throw [UnauthorizedAccessException]::new('Zugriff verweigert')}
}
function Expect-Failure([scriptblock]$Test,[string]$Reason){
    $msg=''
    try{& $Test|Out-Null}catch{$msg=$_.Exception.Message}
    if($msg -notmatch $Reason){throw "Erwartet $Reason, erhalten '$msg'"}
}
function Get-NetIPAddress {
    param($IPAddress,$AddressFamily,$ErrorAction)
    [pscustomobject]@{IPAddress=$IPAddress;PrefixLength=$script:expectedPrefix}
}
function Get-NetFirewallRule {
    [CmdletBinding()]param([string]$PolicyStore,[switch]$TracePolicyStore)
    if($PolicyStore -eq 'ActiveStore'){Check $TracePolicyStore.IsPresent 'Missing policy origin'}
    Denied 'Get-NetFirewallRule'
    foreach($r in $script:win.Values){
        if($PolicyStore -eq 'ActiveStore' -and $script:hide -eq 'win'){continue}
        $r
    }
}
function Get-NetFirewallPortFilter {
    [CmdletBinding()]param($AssociatedNetFirewallRule)
    Denied 'Get-NetFirewallPortFilter'
    $AssociatedNetFirewallRule
}
function Get-NetFirewallAddressFilter {
    [CmdletBinding()]param($AssociatedNetFirewallRule)
    $AssociatedNetFirewallRule
}
function Get-NetFirewallHyperVRule {
    [CmdletBinding()]param([string]$PolicyStore)
    Denied 'Get-NetFirewallHyperVRule'
    foreach($r in $script:hvRules.Values){
        if($PolicyStore -eq 'ActiveStore' -and $script:hide -eq 'hyper'){continue}
        if($PolicyStore -eq 'ActiveStore' -and $script:inactive -and $r.Name -like 'KienzleDoku-*'){
            $clone=$r.PSObject.Copy()
            $clone.EnforcementStatus=$script:inactive
            $clone
        }else{$r}
    }
}
function New-NetFirewallRule {
    [CmdletBinding()]param($Name,$DisplayName,$PolicyStore,$Direction,$Protocol,$LocalPort,$LocalAddress,$RemoteAddress,$Action,$Profile,$Enabled)
    Denied 'New-NetFirewallRule'
    Check ($PolicyStore -eq 'PersistentStore' -and !$script:win.ContainsKey($Name)) 'Unexpected host overwrite'
    $script:win[$Name]=[pscustomobject]@{Name=$Name;DisplayName=$DisplayName;Protocol=$Protocol;LocalPort=@("$LocalPort");LocalAddress=@($LocalAddress);RemoteAddress=@($RemoteAddress);Direction=$Direction;Action=$Action;Profile=$Profile;Enabled=$Enabled;EnforcementStatus='Full';PolicyStoreSourceType='Local'}
    $script:calls+="new:$Name"
}
function New-NetFirewallHyperVRule {
    [CmdletBinding()]param($Name,$DisplayName,$VMCreatorId,$Direction,$Protocol,$LocalPorts,$LocalAddresses,$RemoteAddresses,$Action)
    Denied 'New-NetFirewallHyperVRule'
    Check (!$script:hvRules.ContainsKey($Name)) 'Unexpected HV overwrite'
    $script:hvRules[$Name]=[pscustomobject]@{Name=$Name;DisplayName=$DisplayName;Protocol=$Protocol;LocalPorts=@("$LocalPorts");LocalAddresses=@($LocalAddresses);RemoteAddresses=@($RemoteAddresses);VMCreatorId=$VMCreatorId;Direction=$Direction;Action=$Action;Profiles='Any';Enabled='True';EnforcementStatus='OK';PolicyStoreSourceType='Local'}
    $script:calls+="new:$Name"
}
function Set-NetFirewallRule {
    [CmdletBinding()]param($Name,$PolicyStore,$LocalAddress,$RemoteAddress)
    Denied 'Set-NetFirewallRule'
    $script:win[$Name].LocalAddress=@($LocalAddress)
    $script:win[$Name].RemoteAddress=@($RemoteAddress)
    $script:calls+="set:$Name"
}
function Set-NetFirewallHyperVRule {
    [CmdletBinding()]param($Name,$LocalAddresses,$RemoteAddresses)
    Denied 'Set-NetFirewallHyperVRule'
    $script:hvRules[$Name].LocalAddresses=@($LocalAddresses)
    $script:hvRules[$Name].RemoteAddresses=@($RemoteAddresses)
    $script:calls+="set:$Name"
}
function Remove-NetFirewallRule {
    [CmdletBinding(SupportsShouldProcess=$true)]param([Parameter(Mandatory)]$Name,$PolicyStore)
    Denied 'Remove-NetFirewallRule'
    Check ($PolicyStore -eq 'PersistentStore' -and $script:win.ContainsKey($Name)) 'Missing host rule'
    $script:win.Remove($Name);$script:calls+="del:$Name"
}
function Remove-NetFirewallHyperVRule {
    [CmdletBinding(SupportsShouldProcess=$true)]param([Parameter(Mandatory)]$Name,$PolicyStore)
    Denied 'Remove-NetFirewallHyperVRule'
    Check ($PolicyStore -eq 'PersistentStore' -and $script:hvRules.ContainsKey($Name)) 'Missing HV rule'
    $script:hvRules.Remove($Name);$script:calls+="del:$Name"
}
function Install-Test([int[]]$List=@(8445)){
    $plan=New-KdFirewallPlan $List @() $ip
    Set-KdModuleFirewall $plan
    Set-KdModuleFirewall $plan -Retire
    Assert-KdModuleFirewall $plan
    $script:applied=$plan
}

if($LoadMocksOnly){return}
Reset-Case
$script:fail='Get-NetFirewallHyperVRule'
Install-Test @()
Expect-Failure {Install-Test} '8445.*Get-NetFirewallHyperVRule.*Zugriff verweigert'
Check (!$script:calls.Count) 'A read error changed the firewall'
Expect-Failure {Install-Test @(443)} '443'
Reset-Case
$script:fail='Remove-NetFirewallHyperVRule'
Install-Test @(8443,8444,8445,8446)
Check ($script:calls.Count -eq 8 -and !($script:calls -match '^del:')) 'Must not remove on empty match'
Check ($script:hvRules[$hn].RemoteAddresses[0] -eq '10.0.80.0/21') 'Unexpected CIDR'
Check ($script:hvRules[$hn].LocalAddresses[0] -eq $ip -and $script:win[$wn].RemoteAddress[0] -eq 'LocalSubnet') 'Unexpected scope'
$script:calls=@()
Install-Test @(8443,8444,8445,8446)
Check (!$script:calls.Count) 'Repeated setup changed existing rules'
$script:hvRules.Remove($hn)
Install-Test
Check (($script:calls -join ',') -eq "new:$hn") 'Repair should only create missing rule'
Write-Output 'PASS Empty match, four ports, unchanged update, repair, commander-only and rejected port'

Reset-Case
Install-Test
# Simulate the old identical names in two stores and a host-inherited copy.
$legacy=$script:hvRules[$hn]
$legacy.Name=$wn;$legacy.DisplayName=$wn;$legacy.Protocol=6
$legacy.RemoteAddresses=@('10.0.80.0/255.255.248.0')
$script:hvRules.Remove($hn)
$script:hvRules[$wn]=$legacy
$copy=$legacy.PSObject.Copy()
$copy.PolicyStoreSourceType='HostFirewallLocal'
$script:hvRules['mirror']=$copy
$script:calls=@()
Install-Test
Check (!$script:calls.Count) 'Legacy rule replaced or duplicate created'
$script:expectedPrefix=24
$plan=New-KdFirewallPlan @(8445) @(8445) '10.0.84.99'
Set-KdModuleFirewall $plan
Assert-KdModuleFirewall $plan
Check ($script:hvRules[$wn].RemoteAddresses[0] -eq '10.0.84.0/24') 'HV network not changed'
Check ($script:win[$wn].LocalAddress[0] -eq '10.0.84.99') 'Host address not changed'
Check (!($script:calls -match '^del:')) 'Address change removed a rule'
Check (@(Undo-KdModuleFirewall $plan).Count -eq 0) 'Restore failed'
Check ($script:hvRules[$wn].RemoteAddresses[0] -eq '10.0.80.0/21' -and $script:win[$wn].LocalAddress[0] -eq $ip) 'Previous IP and subnet not restored'
$plan=New-KdFirewallPlan @() @(8445) ''
Set-KdModuleFirewall $plan -Retire
Assert-KdModuleFirewall $plan
Check ($script:win.Count -eq 0 -and $script:hvRules.Count -eq 2 -and $script:hvRules.ContainsKey('mirror')) 'Unowned or inherited rule modified'
Check (@(Undo-KdModuleFirewall $plan).Count -eq 0) 'Retired rules not restored'
Check ($script:win.ContainsKey($wn) -and $script:hvRules.ContainsKey($wn)) 'Rollback failed'
Write-Output 'PASS Legacy same-name pair, inherited copy, netmask, address change, retirement and restoration'

Reset-Case
Install-Test
$script:calls=@()
$script:hvRules[$hn].VMCreatorId='{00000000-0000-0000-0000-000000000001}'
Expect-Failure {Install-Test} '8445.*abweichende Regel'
Check (!$script:calls.Count) 'Foreign VM rule changed'
Reset-Case
Install-Test
$script:calls=@()
$script:win[$wn].LocalPort=@(8445,443)
Expect-Failure {Install-Test} '8445.*abweichende Regel'
Check (!$script:calls.Count) 'Wider rule changed'
Reset-Case
Install-Test
$script:hide='hyper'
Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} '8445.*Get-NetFirewallHyperVRule.*ActiveStore'
$script:hide='win'
Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} '8445.*Get-NetFirewallRule.*ActiveStore'
$script:hide=''
foreach($status in 'NoApplicablePorts','Error','PartiallyEnforced'){
    $script:inactive=$status
    Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} "8445.*ActiveStore.*$status"
}
$script:inactive=''
$script:win[$wn].PolicyStoreSourceType='GroupPolicy'
Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} '8445.*Get-NetFirewallRule.*ActiveStore'
$script:win[$wn].PolicyStoreSourceType='Local'
$script:win[$wn].Enabled='False'
Expect-Failure {Assert-KdModuleFirewall $script:applied -Seconds 0} '8445.*deaktiviert'
Write-Output 'PASS Foreign rule, extra ports, missing, inactive and disabled effective rules'

Reset-Case
$script:fail='New-NetFirewallHyperVRule'
$plan=New-KdFirewallPlan @(8445) @() $ip
Expect-Failure {Set-KdModuleFirewall $plan} '8445.*New-NetFirewallHyperVRule.*Zugriff verweigert'
Check (@(Undo-KdModuleFirewall $plan).Count -eq 0 -and $script:win.Count -eq 0 -and $script:hvRules.Count -eq 1) 'Partial installation not reverted'
$script:fail=''
Install-Test
$plan=New-KdFirewallPlan @() @(8445) ''
$script:fail='Remove-NetFirewallHyperVRule'
Expect-Failure {Set-KdModuleFirewall $plan -Retire} '8445.*Remove-NetFirewallHyperVRule.*Zugriff verweigert'
Check (@(Undo-KdModuleFirewall $plan).Count -eq 0 -and $script:win.Count -eq 1 -and $script:hvRules.Count -eq 2) 'Rollback of partial removal failed'
$script:fail='Set-NetFirewallHyperVRule'
$plan=New-KdFirewallPlan @(8445) @(8445) '10.0.82.123'
Expect-Failure {Set-KdModuleFirewall $plan} '8445.*Set-NetFirewallHyperVRule.*Zugriff verweigert'
$script:win[$wn].LocalAddress=@('10.0.83.10')
Check (@(Undo-KdModuleFirewall $plan).Count -eq 1 -and $script:win[$wn].LocalAddress[0] -eq '10.0.83.10') 'Concurrent change overwritten'
Write-Output 'PASS Permission failures, rollback after partial changes and concurrent administration'

Reset-Case
$script:capability='absent'
function Get-Command {
    param($Name,$ErrorAction)
    if($script:capability -eq 'partial' -and $Name -eq 'New-NetFirewallHyperVRule'){return 'New-NetFirewallHyperVRule'}
}
Install-Test
Check ($script:applied.Warning -match '8445.*Get-NetFirewallHyperVRule' -and $script:calls.Count -eq 1) 'Unavailable Hyper-V must be visible'
$script:capability='partial'
Expect-Failure {Install-Test} '8445.*Get-NetFirewallHyperVRule'
Write-Output 'PASS Windows-only warning, incomplete NetSecurity provider diagnosed'
