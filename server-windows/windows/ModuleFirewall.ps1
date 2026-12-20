# Windows PowerShell 5.1. Bind a nonstandard port only to a declared Data Maintenance service.
$script:KdPorts=@(8443,8444,8445,8446)
function Get-KdFirewallPorts($Config){
    if(!$Config){return}
    if($Config.PSObject.Properties['ModulePorts']){
        foreach($port in @($Config.ModulePorts)){
            if([int]$port -eq 8185){throw 'TCP 8185 ist für den Commander reserviert.'}
            if($port){[int]$port}
        }
    }
    if($Config.PSObject.Properties['DirectCommanderAddress'] -and $Config.DirectCommanderAddress){
        $address=[string]$Config.DirectCommanderAddress
        $ip=[Net.IPAddress]::Parse($address)
        if(!$Config.Commander -or $Config.NetworkMode -ne 'lan' -or $address -ne $Config.NetworkAddress -or
           $address -ne $Config.ModuleAddress -or $ip.AddressFamily -ne 'InterNetwork' -or
           $ip.ToString() -ne $address -or [Net.IPAddress]::IsLoopback($ip) -or $ip.GetAddressBytes()[0] -eq 0 -or
           $ip.GetAddressBytes()[0] -ge 224){throw 'Die IPv4-Adresse für den direkten Commander-Zugriff stimmt nicht mit der LAN-Auswahl überein.'}
        8185
    }
}
function Initialize-KdServicePorts($Current,$Old){
    $script:KdPorts=@(8443,8444,8445,8446)
    foreach($c in @($Current,$Old)){
        if(8185 -in @(Get-KdFirewallPorts $c) -and 8185 -notin $script:KdPorts){$script:KdPorts+=8185}
        if(!$c -or !$c.PSObject.Properties['Services'] -or !$c.Services -or !$c.Services.PSObject.Properties['datenpflege']){continue}
        $dp=$c.Services.datenpflege
        if(!$dp.PSObject.Properties['publicUrl']){continue}
        $url=[uri]$dp.publicUrl
        if($url.Scheme -ne 'https' -or $url.Port -lt 1 -or $url.Port -in @(8185,8443,8445,8446,18765)){throw 'Datenpflege-Port prüfen.'}
        if($url.Port -in $c.ModulePorts){$script:KdPorts+=$url.Port}
    }
}
$script:KdWslCreator = '{40E0AC32-46A5-438A-A0B2-2B479E8F2E90}'

function Invoke-KdFirewallStep([int[]]$ForPorts, [string]$Operation, [scriptblock]$Run) {
    try { & $Run }
    catch {
        $message=$_.Exception.Message
        $id=$_.FullyQualifiedErrorId
        if($id -and $id -ne $message){$message+=" [$id]"}
        throw "Firewall für TCP $($ForPorts -join ', ') – $Operation fehlgeschlagen. $message"
    }
}

function Get-KdModuleSubnet([string]$Address,[int]$Prefix) {
    $ip=[Net.IPAddress]::Parse($Address)
    if($ip.AddressFamily -ne 'InterNetwork' -or $Prefix -lt 1 -or $Prefix -gt 32){
        throw 'Ungültige IPv4-Adresse oder Präfixlänge.'
    }
    $bytes=$ip.GetAddressBytes()
    for($bit=$Prefix;$bit -lt 32;$bit++){
        $idx=[int][Math]::Floor($bit/8)
        $bytes[$idx]=$bytes[$idx] -band (-bnot (128 -shr ($bit % 8)))
    }
    return ($bytes -join '.')+'/'+$Prefix
}

function ConvertTo-KdModuleSubnet([string]$Value){
    $parts=$Value.Split('/')
    if($parts.Count -ne 2){throw 'Kein eindeutiges IPv4-Netz.'}
    $prefix=$parts[1]
    if($prefix.Contains('.')){
        $mask=([Net.IPAddress]::Parse($prefix)).GetAddressBytes()
        $bits=($mask | ForEach-Object {[Convert]::ToString($_,2).PadLeft(8,'0')}) -join ''
        if($bits -notmatch '^1+0*$'){throw 'Ungültige Netzmaske.'}
        $prefix=$bits.TrimEnd('0').Length
    }
    Get-KdModuleSubnet $parts[0] ([int]$prefix)
}

# ActiveStore is an array on Windows. The CIM provider and the NetSecurity
# cmdlets use different names for 1 and 5. Hyper-V uses a separate enum.
function Test-KdEnforcement($Values,[bool]$HyperV){
    $positive=$false
    foreach($value in @($Values)){
        foreach($part in ([string]$value -split ',')){
            $state=$part.Trim()
            if($HyperV){
                if($state -ne 'OK'){return $false}
                $positive=$true
            }elseif($state -in @('Full','Enforced','1')){
                $positive=$true
            }elseif($state -notin @('InactiveProfile','ProfileInactive','5')){
                # An unknown, empty or adverse state always wins, even with Enforced.
                return $false
            }
        }
    }
    return $positive
}

# One bounded observation per managed rule. No addresses, raw output or other rules.
$script:KdFirewallChecks=@{}
function Set-KdRuleEvidence([int]$Port,[bool]$HyperV,[string]$Result,$Values=@()){
    $layer=if($HyperV){'Hyper-V'}else{'Windows'}
    $states=@(foreach($v in @($Values)){
        foreach($part in ([string]$v -split ',')){
            $s=$part.Trim()
            if($s -match '^[A-Za-z0-9_]{1,60}$'){$s}else{'Unknown'}
        }
    })
    $script:KdFirewallChecks["$layer-$Port"]=[pscustomobject]@{
        port=$Port;layer=$layer;result=$Result;states=@($states|Select-Object -First 16)
    }
}

function Get-KdModuleRules([int[]]$Ports, [bool]$HyperV, [string]$Store) {
    $rules=@{}
    if(!$Ports.Count){return $rules}
    foreach($port in $Ports){
        if($port -notin $script:KdPorts){throw "Nicht unterstützter Dienstport $port."}
    }
    # Enumerate before writing. Never pipe a provider query into a removal cmdlet.
    $get=if($HyperV){'Get-NetFirewallHyperVRule'}else{'Get-NetFirewallRule'}
    $all=@(Invoke-KdFirewallStep $Ports "$get ($Store)" {
        if(!$HyperV -and $Store -eq 'ActiveStore'){
            Get-NetFirewallRule -PolicyStore ActiveStore -TracePolicyStore -ErrorAction Stop
        }else{
            & $get -PolicyStore $Store -ErrorAction Stop
        }
    })
    foreach($port in $Ports){
        $names=@("KienzleDoku-WSL-$port")
        if($HyperV){$names+="KienzleDoku-WSL-HV-$port"}
        $found=@($all | Where-Object {
            $_.Name -in $names -and ((!$HyperV -and $Store -eq 'PersistentStore') -or $_.PolicyStoreSourceType -eq 'Local')
        })
        if(!$found.Count){continue}
        if($Store -eq 'ActiveStore'){Set-KdRuleEvidence $port $HyperV 'mismatch'}
        if($found.Count -ne 1){throw "Firewall für TCP $port – $get ($Store) lieferte mehrdeutige Regeln. Bitte die lokalen Regeln prüfen."}
        $rule=$found[0]
        $owned=($rule.DisplayName -eq $rule.Name -and $rule.Direction -eq 'Inbound' -and $rule.Action -eq 'Allow')
        if($HyperV){
            $owned=$owned -and ([string]$rule.VMCreatorId).Trim('{}') -eq $script:KdWslCreator.Trim('{}')
            $protocol=$rule.Protocol
            $localPort=$rule.LocalPorts
            $local=$rule.LocalAddresses
            $remote=$rule.RemoteAddresses
            $profile=$rule.Profiles
        }else{
            $portFilter=Invoke-KdFirewallStep $port 'Get-NetFirewallPortFilter' {
                Get-NetFirewallPortFilter -AssociatedNetFirewallRule $rule -ErrorAction Stop
            }
            $addressFilter=Invoke-KdFirewallStep $port 'Get-NetFirewallAddressFilter' {
                Get-NetFirewallAddressFilter -AssociatedNetFirewallRule $rule -ErrorAction Stop
            }
            $protocol=$portFilter.Protocol
            $localPort=$portFilter.LocalPort
            $local=$addressFilter.LocalAddress
            $remote=$addressFilter.RemoteAddress
            $profile=$rule.Profile
        }
        $ip=([string]($local -join ',') -replace '/(32|255\.255\.255\.255)$','')
        $scope=[string]($remote -join ',')
        if(!$owned -or [string]$protocol -notin @('TCP','6') -or ($localPort -join ',') -ne "$port" -or
            $ip -notmatch '^\d{1,3}(\.\d{1,3}){3}$' -or (!$HyperV -and $scope -ne 'LocalSubnet')){
            throw "Firewall für TCP $port – $get ($Store) fand eine abweichende Regel $($rule.Name). Sie wird nicht verändert."
        }
        if($HyperV){
            $scope=Invoke-KdFirewallStep $port "$get ($Store), Quellnetz prüfen" { ConvertTo-KdModuleSubnet $scope }
        }
        if([string]$rule.Enabled -ne 'True' -or [string]$profile -ne 'Any'){
            if($Store -eq 'ActiveStore'){Set-KdRuleEvidence $port $HyperV 'restricted'}
            throw "Firewall für TCP $port – $get ($Store) meldet die Regel $($rule.Name) als deaktiviert oder im Profil eingeschränkt. Bitte die Richtlinien prüfen."
        }
        if($Store -eq 'ActiveStore'){
            $values=@()
            if($rule.PSObject.Properties['EnforcementStatus']){$values=@($rule.EnforcementStatus)}
            if(!(Test-KdEnforcement $values $HyperV)){
                Set-KdRuleEvidence $port $HyperV 'unconfirmed' $values
                $status=($values -join ', ').Trim()
                if(!$status){$status='Unknown'}
                throw "Firewall für TCP $port – $get ($Store) meldet für $($rule.Name) den Status '$status'. Die Freigabe wurde nicht bestätigt. Bitte die aktive Richtlinie und WSL prüfen."
            }
            Set-KdRuleEvidence $port $HyperV 'active' $values
        }
        $rules[$port]=[pscustomobject]@{Name=$rule.Name;HyperV=$HyperV;Port=$port;Address=$ip;Scope=$scope}
    }
    return $rules
}

function Test-KdSameRule($Left,$Right){
    if(!$Left -or !$Right){return ($null -eq $Left -and $null -eq $Right)}
    return ($Left.Name -eq $Right.Name -and $Left.Address -eq $Right.Address -and $Left.Scope -eq $Right.Scope)
}

function Write-KdModuleRule($Old,$New){
    $item=if($New){$New}else{$Old}
    $name=$item.Name
    $port=$item.Port
    if(!$New){
        if($item.HyperV){
            Invoke-KdFirewallStep $port "Remove-NetFirewallHyperVRule ($name)" {
                Remove-NetFirewallHyperVRule -Name $name -PolicyStore PersistentStore -Confirm:$false -ErrorAction Stop
            }
        }else{
            Invoke-KdFirewallStep $port "Remove-NetFirewallRule ($name)" {
                Remove-NetFirewallRule -Name $name -PolicyStore PersistentStore -Confirm:$false -ErrorAction Stop
            }
        }
        return
    }
    $params=@{Name=$name;ErrorAction='Stop'}
    if($item.HyperV){
        $params.LocalAddresses=$item.Address
        $params.RemoteAddresses=$item.Scope
        if($Old){
            Invoke-KdFirewallStep $port "Set-NetFirewallHyperVRule ($name)" {Set-NetFirewallHyperVRule @params}
        }else{
            Invoke-KdFirewallStep $port "New-NetFirewallHyperVRule ($name)" {
                $null=New-NetFirewallHyperVRule @params -DisplayName $name -Direction Inbound -Action Allow -Protocol TCP -LocalPorts "$port" -VMCreatorId $script:KdWslCreator
            }
        }
    }else{
        $params.PolicyStore='PersistentStore'
        $params.LocalAddress=$item.Address
        $params.RemoteAddress=$item.Scope
        if($Old){
            Invoke-KdFirewallStep $port "Set-NetFirewallRule ($name)" {Set-NetFirewallRule @params}
        }else{
            Invoke-KdFirewallStep $port "New-NetFirewallRule ($name)" {
                $null=New-NetFirewallRule @params -DisplayName $name -Direction Inbound -Action Allow -Protocol TCP -LocalPort $port -Enabled True -Profile Any
            }
        }
    }
}

function New-KdFirewallPlan([int[]]$Ports,[int[]]$PreviousPorts,[string]$Address){
    $allPorts=@(@($Ports)+@($PreviousPorts) | Where-Object {$_} | Sort-Object -Unique)
    $plan=[pscustomobject]@{Entries=@();Undo=(New-Object 'System.Collections.Generic.Stack[object]');Warning=''}
    if(!$allPorts.Count){return $plan}
    if($Ports.Count){
        $subnet=Invoke-KdFirewallStep $Ports 'Get-NetIPAddress' {
            $nic=Get-NetIPAddress -IPAddress $Address -AddressFamily IPv4 -ErrorAction Stop | Select-Object -First 1
            if(!$nic -or $nic.IPAddress -ne $Address){throw 'Ausgewählte IPv4-Adresse ist nicht mehr lokal verfügbar.'}
            Get-KdModuleSubnet $Address $nic.PrefixLength
        }
    }
    $hv=Get-Command Get-NetFirewallHyperVRule -ErrorAction SilentlyContinue
    if(!$hv){
        if(Get-Command New-NetFirewallHyperVRule -ErrorAction SilentlyContinue){
            throw "Firewall für TCP $($allPorts -join ', ') – Get-NetFirewallHyperVRule ist nicht verfügbar. Windows-NetSecurity prüfen."
        }
        $plan.Warning="Die Hyper-V-Firewall für TCP $($allPorts -join ', ') konnte nicht geprüft werden. Get-NetFirewallHyperVRule ist nicht verfügbar. Bitte den Zugriff von einem anderen Arbeitsplatz prüfen."
    }
    # Take both snapshots before changing a host rule. WSL may mirror host rules.
    foreach($hyper in @($false,$true)){
        if($hyper -and !$hv){continue}
        $existing=Get-KdModuleRules $allPorts $hyper 'PersistentStore'
        foreach($port in $allPorts){
            $old=$existing[$port]
            $new=$null
            if($port -in $Ports){
                $name=if($old){$old.Name}elseif($hyper){"KienzleDoku-WSL-HV-$port"}else{"KienzleDoku-WSL-$port"}
                $scope=if($hyper){$subnet}else{'LocalSubnet'}
                $new=[pscustomobject]@{Name=$name;Port=$port;Address=$Address;Scope=$scope;HyperV=$hyper}
            }
            if($old -or $new){
                $plan.Entries+=[pscustomobject]@{Before=$old;After=$new;Port=$port;HyperV=$hyper}
            }
        }
    }
    return $plan
}

function Set-KdModuleFirewall($Plan,[switch]$Retire){
    foreach($entry in $Plan.Entries){
        if(($null -eq $entry.After) -ne $Retire.IsPresent){continue}
        if(Test-KdSameRule $entry.Before $entry.After){continue}
        if($entry.Before){
            # The installer might have spent hours downloading models since planning.
            $now=Get-KdModuleRules @($entry.Port) $entry.HyperV 'PersistentStore'
            if(!(Test-KdSameRule $now[$entry.Port] $entry.Before)){
                throw "Firewall für TCP $($entry.Port) wurde zwischenzeitlich geändert. Bitte die Einrichtung wiederholen."
            }
        }
        Write-KdModuleRule $entry.Before $entry.After
        $Plan.Undo.Push($entry)
    }
}

function Test-KdActiveRules($Plan){
    # Verify the effective rules only after WSL has actually started.
    foreach($hyper in @($false,$true)){
        $entries=@($Plan.Entries | Where-Object {$_.HyperV -eq $hyper})
        if(!$entries.Count){continue}
        $cmd=if($hyper){'Get-NetFirewallHyperVRule'}else{'Get-NetFirewallRule'}
        $actual=Get-KdModuleRules @($entries.Port) $hyper 'ActiveStore'
        foreach($entry in $entries){
            if(!(Test-KdSameRule $actual[$entry.Port] $entry.After)){
                $reason=if($actual[$entry.Port]){'mismatch'}else{'missing'}
                Set-KdRuleEvidence $entry.Port $hyper $reason
                throw "Firewall für TCP $($entry.Port) – $cmd (ActiveStore) zeigt eine fehlende oder abweichende Freigabe. Bitte die Windows-Richtlinien prüfen."
            }
        }
    }
}

function Assert-KdModuleFirewall($Plan,[int]$Seconds=15){
    $script:KdFirewallChecks=@{}
    if(!$Plan.Entries.Count){return}
    $timer=[Diagnostics.Stopwatch]::StartNew()
    do{
        $script:KdFirewallChecks=@{}
        try{Test-KdActiveRules $Plan;return}
        catch{
            if($timer.Elapsed.TotalSeconds -ge $Seconds -or $_.Exception.Message -notmatch 'fehlende oder abweichende Freigabe|NoApplicablePorts|NotTargetPlatform|Status ''(InactiveProfile|ProfileInactive|5|Unknown)'''){throw}
            Start-Sleep -Milliseconds 1000
        }
    }while($true)
}
# Only retain a pending service after all new openings were rolled back.
# Never retain it with an altered prior rule, permissive policy or an
# unverified local rule. A provider failure falls back to service rollback.
function Test-KdRestoredFirewall($Plan){
    if(!$Plan.Entries.Count -or $Plan.Undo.Count){return $false}
    if(@($Plan.Entries | Where-Object {$_.Before -or !$_.After}).Count){return $false}
    $profiles=@(Get-NetFirewallProfile -PolicyStore ActiveStore -ErrorAction Stop)
    foreach($name in 'Domain','Private','Public'){
        $profile=@($profiles|Where-Object {$_.Name -eq $name})
        if($profile.Count -ne 1 -or [string]$profile[0].Enabled -ne 'True' -or
           [string]$profile[0].DefaultInboundAction -ne 'Block'){return $false}
    }
    foreach($hyper in @($false,$true)){
        $entries=@($Plan.Entries|Where-Object {$_.HyperV -eq $hyper})
        if(!$entries.Count){return $false}
        $names=@($entries.After.Name)
        $cmd=if($hyper){'Get-NetFirewallHyperVRule'}else{'Get-NetFirewallRule'}
        foreach($store in 'PersistentStore','ActiveStore'){
            $argsStore=@{PolicyStore=$store;ErrorAction='Stop'}
            if(!$hyper -and $store -eq 'ActiveStore'){$argsStore.TracePolicyStore=$true}
            if(@(& $cmd @argsStore|Where-Object {$_.Name -in $names}).Count){return $false}
        }
    }
    return $true
}

function Undo-KdModuleFirewall($Plan){
    while($Plan.Undo.Count){
        $entry=$Plan.Undo.Pop()
        try{
            $now=Get-KdModuleRules @($entry.Port) $entry.HyperV 'PersistentStore'
            if(Test-KdSameRule $now[$entry.Port] $entry.Before){continue}
            if(!(Test-KdSameRule $now[$entry.Port] $entry.After)){
                throw "Firewall für TCP $($entry.Port) wurde zwischenzeitlich geändert. Die fremde Änderung bleibt erhalten."
            }
            Write-KdModuleRule $entry.After $entry.Before
        }catch{
            "Rücknahme für TCP $($entry.Port) fehlgeschlagen. $($_.Exception.Message)"
        }
    }
}
