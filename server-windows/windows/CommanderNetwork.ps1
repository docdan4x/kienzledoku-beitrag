# Windows PowerShell 5.1. No credential, query string or response body in diagnostics.
function Invoke-KdWait([scriptblock]$Probe,[string]$Label,[int]$Seconds=60,[int]$Delay=1500) {
    $timer=[Diagnostics.Stopwatch]::StartNew()
    $attempt=0
    do{
        $attempt++
        try{ & $Probe; return }
        catch{
            $reason=$_.Exception.Message
            if($reason -like 'STOP *'){throw $reason.Substring(5)}
            if($timer.Elapsed.TotalSeconds -ge $Seconds){
                throw "$Label nach $attempt Versuchen fehlgeschlagen. $reason"
            }
            Start-Sleep -Milliseconds $Delay
        }
    }while($true)
}

function Test-KdCommanderStatus($Status,[string]$Role) {
    if($Status.name -ne 'kienzledoku-commander'){throw 'STOP Unerwarteter Dienst an Port 8185.'}
    if($Status.last_error){throw 'Commander meldet einen internen Fehler.'}
    if($Role -in @('full','asr','') -and !$Status.asr_ready -and
       !($Status.PSObject.Properties['asr_on_demand'] -and $Status.asr_on_demand)){
        throw 'Spracherkennung noch nicht bereit.'
    }
}

function Invoke-KdNetsh([string[]]$Arguments,[switch]$Capture){
    $output=& "$env:SystemRoot\System32\netsh.exe" @Arguments
    if($LASTEXITCODE){throw "Die Windows-Portweiterleitung für TCP 8185 konnte nicht geprüft oder geändert werden (netsh $LASTEXITCODE)."}
    if($Capture){return $output}
}

function Get-KdForward([string]$IP) {
    $text=Invoke-KdNetsh @('interface','portproxy','show','v4tov4') -Capture
    $kind='none'
    foreach($line in ($text -split '\r?\n')){
        if($line -notmatch '^\s*(\S+)\s+8185\s+(\S+)\s+(\d+)\s*$'){continue}
        if($Matches[1] -in @('0.0.0.0','*')){return 'foreign'}
        if($Matches[1] -ne $IP){continue}
        if($Matches[2] -ne '127.0.0.1' -or $Matches[3] -ne '8185' -or $kind -ne 'none'){return 'foreign'}
        $kind='local'
    }
    return $kind
}

function Assert-KdLocalAddress([string]$Address){
    if(!(Get-NetIPAddress -AddressFamily IPv4 -IPAddress $Address -ErrorAction SilentlyContinue)){
        throw 'STOP Ausgewählte Netzwerk-IP ist auf diesem Rechner nicht vorhanden. Bitte die Verbindungseinstellungen prüfen.'
    }
}

function Test-KdListener([string]$IP){
    $rows=@(Get-NetTCPConnection -State Listen -ErrorAction Stop | Where-Object {
        $_.LocalPort -eq 8185 -and $_.LocalAddress -in @($IP,'0.0.0.0','::')
    })
    return ($rows.Count -gt 0)
}

function Get-KdHttpStatus([string]$IP,[string]$Token){
    $req=[Net.HttpWebRequest]::Create("http://"+$IP+":8185/v1/runtime/status")
    $req.Proxy=$null
    $req.AllowAutoRedirect=$false
    $req.Timeout=4000
    $req.ReadWriteTimeout=4000
    $req.KeepAlive=$false
    if($Token){$req.Headers['Authorization']='Bearer '+$Token}
    try{
        $response=$req.GetResponse()
        try{
            if([int]$response.StatusCode -ne 200){throw ('STOP HTTP '+[int]$response.StatusCode)}
            $reader=New-Object IO.StreamReader($response.GetResponseStream())
            try{return ($reader.ReadToEnd()|ConvertFrom-Json)}finally{$reader.Dispose()}
        }finally{$response.Dispose()}
    }catch{
        $ex=$_.Exception
        if($ex.Message -like 'STOP *'){throw}
        $detail=@()
        while($ex){
            if($ex -is [Net.WebException]){
                $detail+=[string]$ex.Status
                if($ex.Response){
                    $code=[int]$ex.Response.StatusCode
                    $ex.Response.Dispose()
                    if($code -ge 400 -and $code -lt 500){throw "STOP HTTP $code. Commander-Zugang und Adresse prüfen."}
                    $detail+="HTTP $code"
                }
            }elseif($ex -is [Net.Sockets.SocketException]){
                $detail+=("$($ex.SocketErrorCode) ($($ex.NativeErrorCode))")
            }
            $ex=$ex.InnerException
        }
        if(!$detail){$detail+='Keine gültige Statusantwort'}
        throw ($detail -join ', ')
    }
}

function Assert-KdCommander([string]$Address,[string]$Token,[string]$Role,[string]$LogDir='',[int]$Seconds=60,[scriptblock]$Repair=$null){
    $lan=$Address -ne '127.0.0.1'
    $label=if($lan){'LAN'}else{'Lokal'}
    $trace=[ordered]@{Phase=$label;Port=8185;Attempts=0;Listener=$false;Http=$false;Result='pending';Code='';Repair='none';FirstCode=''}
    if($lan){$trace.Mode=if($Repair){'portproxy'}else{'mirrored'}}
    $target=$label+' '+$Address+':8185'
    try{
        Invoke-KdWait {
            $trace.Attempts++
            if($lan){
                # A missing CIM row alone says nothing about reachability in mirrored WSL.
                try{$trace.Listener=Test-KdListener $Address}catch{$trace.Listener=$null}
                Assert-KdLocalAddress $Address
            }
            try{
                $status=Get-KdHttpStatus $Address $Token
                $trace.Http=$true
                Test-KdCommanderStatus $status $Role
                if(!$lan){$trace.Listener=$true}
                $trace.Code=''
            }catch{
                $why=$_.Exception.Message
                $trace.Code=if($why -match 'HTTP \d{3}|ConnectionRefused|TimedOut|ConnectFailure|NameResolutionFailure|ReceiveFailure|ConnectionClosed|Timeout'){$Matches[0]}else{'Status'}
                if(!$trace.FirstCode){$trace.FirstCode=$trace.Code}
                # Allow time for IP Helper to bind. Never reset on HTTP, status or authentication errors.
                if($lan -and $Repair -and $trace.Repair -eq 'none' -and !$trace.Http -and
                    $trace.Attempts -ge 3 -and $why -notmatch 'STOP |HTTP ' -and
                    $trace.Code -in @('ConnectionRefused','TimedOut','ConnectFailure','Timeout','ReceiveFailure','ConnectionClosed')){
                    $trace.Repair='failed'
                    try{& $Repair}catch{throw ('STOP LAN-Weiterleitung konnte nicht erneuert werden. '+$_.Exception.Message)}
                    $trace.Repair='rebuilt'
                }
                throw $why
            }
        } $target $Seconds
        $trace.Result='ok'
    }catch{
        $trace.Result='failed'
        $hint=if($trace.Repair -eq 'rebuilt'){' Die Weiterleitung wurde bereits erneuert. IP-Hilfsdienst und Portbelegung prüfen.'}else{''}
        throw "$target – $($_.Exception.Message)$hint"
    }finally{
        if($LogDir){
            $trace.Time=(Get-Date).ToString('o')
            try{Write-Json (Join-Path $LogDir "commander-$label.json") $trace}catch{Write-Warning 'Netzwerkdiagnose konnte nicht gespeichert werden.'}
        }
    }
}

function Remove-KdForward([string]$IP,$Binding=$null) {
    if([Net.IPAddress]::Parse($IP).AddressFamily -ne 'InterNetwork'){throw 'Ungültige bisherige IPv4-Adresse.'}
    $kind=Get-KdForward $IP
    if($kind -eq 'foreign'){throw "Abweichende Portweiterleitung für $IP an Port 8185. Fremde Regel bleibt erhalten."}
    if($Binding -and $kind -ne 'local'){throw 'Die Weiterleitung auf TCP 8185 hat sich geändert.'}
    if($kind -eq 'local'){
        Invoke-KdNetsh @('interface','portproxy','delete','v4tov4',('listenaddress='+$IP),'listenport=8185')
        if($Binding){$Binding.RemovedForward=$true}
        Invoke-KdWait {
            if((Get-KdForward $IP) -ne 'none' -or (Test-KdListener $IP)){
                throw 'Vorherige Portweiterleitung noch aktiv.'
            }
        } 'netsh portproxy delete TCP 8185' 15
    }
}

# Snapshot the old Windows forwarding path before WSL tries to bind the LAN IP.
# Both the installer marker and the live objects must identify the same endpoint.
function Get-KdLegacyBinding([string]$Marker,[string]$Target){
    $address=''
    if(Test-Path -LiteralPath $Marker){
        $old=Read-Json $Marker
        $ip=[Net.IPAddress]::Parse([string]$old.Address)
        if($old.Port -ne 8185 -or $ip.AddressFamily -ne 'InterNetwork' -or
           [Net.IPAddress]::IsLoopback($ip) -or $ip.ToString() -ne $old.Address -or
           $ip.GetAddressBytes()[0] -eq 0 -or $ip.GetAddressBytes()[0] -ge 224){
            throw 'Die frühere Freigabe auf TCP 8185 ist nicht eindeutig zugeordnet.'
        }
        $address=$ip.ToString()
    }
    if($Target -and $Target -ne $address -and (Get-KdForward $Target) -ne 'none'){
        throw 'Fremde Windows-Portweiterleitung auf TCP 8185. Der Eintrag bleibt erhalten.'
    }
    if(!$address){return}
    $kind=Get-KdForward $address
    if($kind -eq 'foreign'){throw 'Abweichende Weiterleitung auf TCP 8185. Der Eintrag bleibt erhalten.'}
    $rule=@(Get-NetFirewallRule -PolicyStore PersistentStore -ErrorAction Stop | Where-Object {$_ -and $_.Name -eq 'kienzledoku-server-8185'})
    if($rule.Count){
        if($rule.Count -ne 1){throw 'Mehrdeutige alte Firewallregel auf TCP 8185.'}
        $r=$rule[0]
        $port=Get-NetFirewallPortFilter -AssociatedNetFirewallRule $r -ErrorAction Stop
        $filter=Get-NetFirewallAddressFilter -AssociatedNetFirewallRule $r -ErrorAction Stop
        $local=($filter.LocalAddress -join ',') -replace '/(32|255\.255\.255\.255)$',''
        if($r.DisplayName -ne 'kienzledoku Server (8185)' -or $r.Direction -ne 'Inbound' -or
           $r.Action -ne 'Allow' -or [string]$r.Enabled -ne 'True' -or [string]$r.Profile -ne 'Any' -or
           [string]$port.Protocol -notin @('TCP','6') -or ($port.LocalPort -join ',') -ne '8185' -or
           $local -ne $address -or ($filter.RemoteAddress -join ',') -ne 'LocalSubnet'){
            throw 'Abweichende alte Firewallregel auf TCP 8185. Die Regel bleibt erhalten.'
        }
    }
    [pscustomobject]@{Address=$address;Forward=($kind -eq 'local');Rule=($rule.Count -eq 1);RemovedForward=$false;RemovedRule=$false}
}

function Remove-KdLegacyBinding($Binding){
    if(!$Binding){return}
    if($Binding.Forward){
        Remove-KdForward $Binding.Address $Binding
    }
    if($Binding.Rule){
        Remove-NetFirewallRule -Name 'kienzledoku-server-8185' -PolicyStore PersistentStore -Confirm:$false -ErrorAction Stop
        $Binding.RemovedRule=$true
    }
}

function Restore-KdLegacyBinding($Binding){
    if(!$Binding){return}
    $address=$Binding.Address
    if($Binding.RemovedForward){
        if((Get-KdForward $address) -ne 'none' -or (Test-KdListener $address)){
            throw 'TCP 8185 ist inzwischen belegt. Alte Weiterleitung konnte nicht wiederhergestellt werden.'
        }
        Invoke-KdNetsh @('interface','portproxy','add','v4tov4',('listenaddress='+$address),'listenport=8185','connectaddress=127.0.0.1','connectport=8185')
        Invoke-KdWait {
            if((Get-KdForward $address) -ne 'local'){throw 'Alte Weiterleitung fehlt.'}
        } 'Windows-Weiterleitung TCP 8185 wiederherstellen' 15
    }
    if($Binding.RemovedRule){
        $null=New-NetFirewallRule -Name 'kienzledoku-server-8185' -DisplayName 'kienzledoku Server (8185)' -Direction Inbound -Action Allow -Enabled True -Protocol TCP -LocalPort 8185 -LocalAddress $address -RemoteAddress LocalSubnet -Profile Any -PolicyStore PersistentStore -ErrorAction Stop
    }
}
