# Privileged steps only. Record and the T2med protocol belong to the desktop user.
param([Parameter(Mandatory=$true)][string]$Request,[string]$OwnerSid,[ValidatePattern('^[0-9a-f]{32}$')][string]$Id)
$ErrorActionPreference='Stop'
$server=Join-Path $PSScriptRoot 'server'
Import-Module (Join-Path $server 'windows\Core.psm1') -Force
$ps=Join-Path $env:SystemRoot 'System32\WindowsPowerShell\v1.0\powershell.exe'
$svc='KienzleDoku'
$reg='HKLM:\SOFTWARE\KienzleDoku\Server'
$caller=New-Object Security.Principal.SecurityIdentifier($OwnerSid)
$state=Split-Path $Request -Parent
$public=Join-Path $env:ProgramData 'KienzleDoku'
function Check-Path([string]$path){
    if((Get-Item -LiteralPath $path -Force).Attributes -band [IO.FileAttributes]::ReparsePoint){throw "Verknüpfung als Installationsziel unzulässig: $path"}
}
function Safe-Dir([string]$path){
    [IO.Directory]::CreateDirectory($path)|Out-Null
    Check-Path $path
}
function Protect([string]$path,[string]$account='', [string]$permission='RX',[switch]$ReadUser){
    $rules=@('*S-1-5-18:(OI)(CI)F','*S-1-5-32-544:(OI)(CI)F')
    if($account){$rules+='*'+$account+':(OI)(CI)'+$permission}
    if($ReadUser){$rules+='*'+$caller.Value+':(OI)(CI)RX'}
    & icacls.exe $path /inheritance:r /grant:r @rules | Out-Null
    if($LASTEXITCODE){throw "Zugriffsrechte für $path konnten nicht eingerichtet werden."}
}
function Machine-Command([string]$exe,[string]$arg,$data){
    $si=New-Object Diagnostics.ProcessStartInfo
    $si.FileName=$exe;$si.Arguments=$arg;$si.UseShellExecute=$false;$si.CreateNoWindow=$true
    $si.RedirectStandardInput=$true;$si.RedirectStandardOutput=$true;$si.RedirectStandardError=$true
    $si.StandardOutputEncoding=$si.StandardErrorEncoding=[Text.Encoding]::UTF8
    $p=[Diagnostics.Process]::Start($si)
    try{
        $stdout=$p.StandardOutput.ReadToEndAsync();$stderr=$p.StandardError.ReadToEndAsync()
        if($data){
            $bytes=[Text.Encoding]::UTF8.GetBytes(($data|ConvertTo-Json -Compress -Depth 24))
            $p.StandardInput.BaseStream.Write($bytes,0,$bytes.Length)
        }
        $p.StandardInput.Close()
        if(!$p.WaitForExit(180000)){throw "Zeitüberschreitung bei $arg."}
        $raw=$stdout.GetAwaiter().GetResult().Trim()
        if($p.ExitCode){
            $detail=$stderr.GetAwaiter().GetResult().Trim()
            if($raw.StartsWith('{')){$detail=($raw|ConvertFrom-Json).message}
            throw "Modulschritt $arg fehlgeschlagen. $detail"
        }
        if($raw.StartsWith('{')){return ($raw|ConvertFrom-Json)}
        return $raw
    }finally{$p.Dispose()}
}
# Only installed SMS program files inherit user RX. Backups and user queues stay private.
function Set-SmsProgramAccess {
    $target=Join-Path $env:ProgramFiles 'KienzleDoku SMS'
    Check-Path $target
    $pending=New-Object 'System.Collections.Generic.Stack[string]'
    $pending.Push($target)
    while($pending.Count -gt 0){
        $path=$pending.Pop()
        Check-Path $path
        if([IO.Directory]::Exists($path)){
            foreach($child in [IO.Directory]::EnumerateFileSystemEntries($path)){$pending.Push($child)}
            $acl=New-Object Security.AccessControl.DirectorySecurity
            $acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)(A;OICI;FRFX;;;BU)')
        }else{
            $acl=New-Object Security.AccessControl.FileSecurity
            $acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;;FA;;;BA)(A;;FA;;;SY)(A;;FRFX;;;BU)')
        }
        Set-Acl -LiteralPath $path -AclObject $acl
    }
}
function Setup-Workstation {
    $bin=Join-Path $env:ProgramFiles 'KienzleDoku Connect'
    Safe-Dir $bin
    $exe=Join-Path $bin 'kienzleconnect.exe'
    $config=Join-Path $public 'kienzledoku.toml'
    if(Test-Path $config){Check-Path $config;Copy-Item $config "$reply\before.toml"}
    if(Test-Path $exe){Copy-Item $exe "$reply\connect.bak"}
    $sms=$null;$smsApplied=$false
    try{
        $sourceExe="$PSScriptRoot\client\kienzleconnect.exe"
        if(!$ui.resume_attempt -or !(Test-Path -LiteralPath $exe) -or
           (Get-FileHash -LiteralPath $sourceExe).Hash -ne (Get-FileHash -LiteralPath $exe).Hash){
            Copy-Item $sourceExe $exe -Force
        }
        if((Machine-Command $exe '--version' $null) -notmatch '2\.2\.0$'){throw 'Falsche Connect-Version.'}
        $changes=@()
        $actions=$ui.role_actions.workstations
        foreach($item in $actions.PSObject.Properties){
            if($item.Value -eq 'keep' -or $item.Name -eq 'diktat'){continue}
            if($item.Name -notin @('sms','record','ocr','datenpflege','befundwand','sumup') -or $item.Value -notin @('disable','remove')){throw 'Ungültige Arbeitsplatzänderung.'}
            $entry=@{module=$item.Name;role='workstation';enabled=$false}
            if($item.Value -eq 'remove'){
                if($item.Name -eq 'sms'){$entry.adapter=''}
                elseif($item.Name -notin @('record','datenpflege')){
                    $entry.mode='server';$entry.url='';$entry.ca_file='';$entry.adapter=''
                }
            }
            $changes+=$entry
        }
        if($ui.record -or $ui.diktat){$changes+=@{module='record';role='workstation';enabled=$true}}
        if($ui.sms){
            $changes+=@{module='sms';role='workstation';enabled=$true;adapter=(Join-Path $env:ProgramFiles 'KienzleDoku SMS\kienzledoku-sms.exe')}
        }
        foreach($module in @($ui.workstations)){
            if($module -notin @('ocr','datenpflege','befundwand','sumup')){throw 'Unbekannter Arbeitsplatz.'}
            $entry=@{module=$module;role='workstation';enabled=$true;mode='server';url=$ui.module_urls.$module}
            $settings=$ui.module_options.workstation.$module
            foreach($key in @('ca_file')){
                if($settings -and $settings.PSObject.Properties[$key] -and $settings.$key){$entry[$key]=$settings.$key}
            }
            $changes+=$entry
        }
        $patch=@{changes=$changes;t2med=@{target=$ui.t2med_url;cdn_port=$ui.cdn_port}}
        $patch.t2med.ca_file=[string]$ui.ca_file
        $patch.reviewed_revision=[string]$ui.review_revision
        if($ui.approved_pins){$patch.pins=@($ui.approved_pins)}
        $plan=Machine-Command $exe '--suite-plan' $patch
        # Always plan against the reviewed revision. A retry with an identical
        # configuration needs no second write or new approval of an old pin.
        if(!$ui.resume_attempt -or !$plan.PSObject.Properties['changes'] -or @($plan.changes).Count){
            $patch.revision=$plan.revision
            $null=Machine-Command $exe '--suite-apply' $patch
        }
        if($actions.sms -eq 'remove'){
            $package=Join-Path $reply 'sms'
            Expand-Archive "$PSScriptRoot\modules\sms.zip" $package
            $sms=Join-Path $package 'bin\module-installer.exe'
            $baseReq=@{schema=1;id='sms';role='workstation'}
            if((Machine-Command $sms detect $baseReq).status -ne 'absent'){
                $change=$baseReq+@{intent='remove';settings=@{}}
                $proposal=Machine-Command $sms plan $change
                $null=Machine-Command $sms remove ($change+@{transactionId=$Id;revision=$proposal.revision})
                $smsApplied=$true
            }
        }
        if($ui.sms){
            $py=@(315,314,313,312,311|ForEach-Object{Join-Path $env:ProgramFiles "Python$_\python.exe"}|Where-Object{Test-Path $_})
            if(!$py.Count){
                $python=Join-Path $env:ProgramFiles 'Python312'
                if(Test-Path $python){throw 'Python312 ist unvollständig. Systemweites Python 3.11–3.15 für SMS prüfen.'}
                Expand-Archive "$PSScriptRoot\modules\python.zip" $python
            }
            $php=Join-Path $env:ProgramFiles 'KienzleDoku\PHP'
            if(!(Test-Path $php)){
                Safe-Dir (Split-Path $php -Parent)
                Expand-Archive "$PSScriptRoot\modules\php.zip" $php
                @(('extension_dir="'+$php+'\ext"'),'extension=curl','extension=openssl','extension=mbstring','extension=pdo_sqlite')|Set-Content "$php\php.ini" -Encoding ASCII
            }
            $package=Join-Path $reply 'sms'
            Expand-Archive "$PSScriptRoot\modules\sms.zip" $package
            $sms=Join-Path $package 'bin\module-installer.exe'
            $baseReq=@{schema=1;id='sms';role='workstation'}
            $null=Machine-Command $sms detect $baseReq
            $intent=if(Test-Path "$env:ProgramFiles\KienzleDoku SMS\kienzledoku-sms.exe"){'update'}else{'install'}
            $change=$baseReq+@{intent=$intent;settings=@{mode='local'}}
            $proposal=Machine-Command $sms plan $change
            $null=Machine-Command $sms apply ($change+@{transactionId=$Id;revision=$proposal.revision})
            $smsApplied=$true
            $null=Machine-Command $sms check $baseReq
            # Also runs for an unchanged, previously inaccessible 2.1.2 payload.
            Set-SmsProgramAccess
        }
        $null=Machine-Command $exe '--check' $null
    }catch{
        $cause=$_
        if($smsApplied){try{$null=Machine-Command $sms rollback ($baseReq+@{transactionId=$Id})}catch{}}
        if(Test-Path "$reply\before.toml"){Copy-Item "$reply\before.toml" $config -Force}
        elseif(Test-Path $config){Remove-Item $config -Force}
        if(Test-Path "$reply\connect.bak"){Copy-Item "$reply\connect.bak" $exe -Force}
        throw $cause
    }
}
function Network([string]$action,[string]$cfg){
    & $ps -NoProfile -NonInteractive -ExecutionPolicy Bypass -File "$server\windows\Engine.ps1" -Action $action -ConfigPath $cfg
    if($LASTEXITCODE -eq 3010){throw 'Windows-Komponenten aktiviert. Bitte Windows neu starten und das Setup erneut öffnen.'}
    if($LASTEXITCODE){
        $status=Read-Json (Join-Path (Split-Path $cfg -Parent) 'progress.json')
        throw "Windows-Schritt $action fehlgeschlagen. $($status.Message)"
    }
}
function Set-KdStage([string]$Name){
    $script:stage=$Name
    Write-Json "$reply\step.json" @{stage=$Name;completed=$script:completed}
}
function Finish-KdNetwork {
    Set-KdStage 'network'
    if($cfg.Commander){
        $token=([IO.File]::ReadAllText("$base\Config\client.token")).Trim()
        Assert-KdCommander '127.0.0.1' $token $cfg.ServerRole "$base\Logs"
        if($cfg.PSObject.Properties['DirectCommanderAddress'] -and $cfg.DirectCommanderAddress){
            try{
                Assert-KdCommander $cfg.DirectCommanderAddress $token $cfg.ServerRole "$base\Logs"
            }catch{
                throw "Commander lokal bereit. Der direkte WSL-Zugriff über TCP 8185 ist fehlgeschlagen. $($_.Exception.Message) Bitte die gewählte IPv4-Adresse und das gespiegelte WSL-Netz prüfen und den Netzwerkschritt erneut versuchen."
            }
        }elseif(!$cfg.PSObject.Properties['DirectCommanderAddress'] -or $cfg.NetworkMode -eq 'lan'){
            $netFile="$base\Config\network-request.json"
            # Configure only the LAN binding. Keep the working local service and other modules.
            $binding=[pscustomobject]@{StateDirectory="$base\Config";Base=$base;NetworkMode=$cfg.NetworkMode;NetworkAddress=$cfg.NetworkAddress;NetworkRemove=$false;RepairForward=$false;TokenFile='';VerifyModelFiles=$true;CleanupModelStaging=$false}
            $hadNetwork=Test-Path "$base\Config\network-owned.json"
            $prior=if($hadNetwork){(Read-Json "$base\Config\network-owned.json").Address}
            try{
                Write-Json $netFile $binding
                Network Network $netFile
                if($cfg.NetworkMode -eq 'lan'){
                    Assert-KdCommander $cfg.NetworkAddress $token $cfg.ServerRole "$base\Logs" -Repair {
                        # Recheck loopback before touching the one owned forwarding entry.
                        $localStatus=Get-KdHttpStatus '127.0.0.1' $token
                        Test-KdCommanderStatus $localStatus $cfg.ServerRole
                        $binding.RepairForward=$true
                        try{
                            Write-Json $netFile $binding
                            Network Network $netFile
                        }finally{$binding.RepairForward=$false}
                    }
                }
            }catch{
                $reason=$_.Exception.Message
                $changed=Test-Path "$base\Config\network-owned.json"
                # A failed switch can leave the old marker even after its forwarding entry was removed.
                if(!$hadNetwork -or !$changed -or $binding.NetworkAddress -ne $prior -or (Read-Json "$base\Config\network-owned.json").Address -ne $prior){
                    try{
                        $binding.NetworkRemove=!$hadNetwork
                        if($hadNetwork){$binding.NetworkAddress=$prior;$binding.NetworkMode='lan'}
                        Write-Json $netFile $binding
                        Network Network $netFile
                    }catch{$reason+=" Rücknahme der LAN-Änderung prüfen. "+$_.Exception.Message}
                }
                # Save the actual binding. The requested LAN address stays in the user profile for retry.
                $saved=Read-Json $save
                $saved.NetworkMode='local';$saved.NetworkAddress=''
                if(Test-Path "$base\Config\network-owned.json"){
                    $saved.NetworkAddress=(Read-Json "$base\Config\network-owned.json").Address
                    $saved.NetworkMode='lan'
                }
                Write-Json $save $saved
                Save-KdCompleted $marker $key $OwnerSid (Get-FileHash -LiteralPath $save).Hash
                throw "Commander lokal bereit. LAN-Prüfung für TCP 8185 fehlgeschlagen. $reason Bitte nur den Netzwerkschritt erneut versuchen."
            }finally{Remove-Item -LiteralPath $netFile -ErrorAction SilentlyContinue}
        }
        $saved=Read-Json $save
        $saved.NetworkMode=$cfg.NetworkMode;$saved.NetworkAddress=$cfg.NetworkAddress
        Write-Json $save $saved
        [IO.File]::WriteAllText("$reply\client.token",$token)
        & icacls.exe "$reply\client.token" /grant ('*'+$caller.Value+':M')|Out-Null
        if($LASTEXITCODE){throw 'Lokaler Commander-Zugang konnte nicht übergeben werden.'}
    }
    Save-KdCompleted $marker $key $OwnerSid (Get-FileHash -LiteralPath $save).Hash
    $script:completed+=@('network')
}
# A pending first installation may keep its healthy loopback Commander running.
# Never promote it to automatic start or open the LAN connection before approval.
function Save-KdLocalRetry {
    if(($cfg.PSObject.Properties['DirectCommanderAddress'] -and $cfg.DirectCommanderAddress) -or
       !$cfg.Commander -or $installed.Ready -or $ui.legacy_disk -or
       (Test-Path -LiteralPath "$base\Config\network-owned.json")){return $false}
    if(!($script:KdFirewallChecks.Values | Where-Object {$_.result -in @('unconfirmed','missing')})){return $false}
    try{
        if(!(Test-KdRestoredFirewall $firewall)){return $false}
        if((Get-Service $svc).Status -ne 'Running'){return $false}
        $proof=Read-Json "$base\Logs\service.json"
        if(!$proof.Ready -or $proof.Request -ne $Id){return $false}
        $token=([IO.File]::ReadAllText("$base\Config\client.token")).Trim()
        Assert-KdCommander '127.0.0.1' $token $cfg.ServerRole "$base\Logs" -Seconds 4
        $saved=Read-Json $save
        $saved.NetworkMode='local';$saved.NetworkAddress=''
        Write-Json $save $saved
        Set-ItemProperty $reg OwnerSid $OwnerSid
        Save-KdCompleted $pendingMarker $key $OwnerSid (Get-FileHash -LiteralPath $save).Hash
        return $true
    }catch{return $false}
}

function Complete-KdService {
    Set-Service $svc -StartupType Automatic
    & sc.exe failure $svc reset= 86400 actions= restart/30000/restart/60000/restart/120000|Out-Null
    & sc.exe failureflag $svc 1|Out-Null
    Set-ItemProperty $reg OwnerSid $OwnerSid
    Set-ItemProperty $reg Ready 1
    Save-KdCompleted $marker $key $OwnerSid (Get-FileHash -LiteralPath $save).Hash
    Remove-Item -LiteralPath $pendingMarker -Force -ErrorAction SilentlyContinue
    $script:completed+=@('firewall')
    if(Test-Path "$base\Temp\Import"){Remove-Item "$base\Temp\Import" -Recurse -Force -ErrorAction SilentlyContinue}
}

function Install-Service {
    Set-KdStage 'windows'
    $base=$ui.install_directory
    if($base -notmatch '^[A-Za-z]:\\kienzledoku$' -or (New-Object IO.DriveInfo($base.Substring(0,1))).DriveType -ne 'Fixed'){throw 'Lokales Ziellaufwerk erforderlich.'}
    $installed=Get-ItemProperty $reg -ErrorAction SilentlyContinue
    $acct='KDService'
    $current=Get-Service $svc -ErrorAction SilentlyContinue
    if($installed){
        if($installed.Root -ne $base){throw 'Vorhandenen Dienst am bisherigen Speicherort aktualisieren.'}
        $sid=$installed.Sid
        if((Get-LocalUser $acct).SID.Value -ne $sid){throw 'Das Dienstkonto hat sich geändert.'}
        Check-Path $base
    }else{
        if($current -or (Get-LocalUser $acct -ErrorAction SilentlyContinue) -or (Test-Path $base)){throw "Ziel, Dienst oder Konto KDService bereits belegt. Fremde Installationen werden nicht überschrieben."}
        $secret=ConvertTo-SecureString ('K!5a'+[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')) -AsPlainText -Force
        $user=New-LocalUser $acct -Password $secret -PasswordNeverExpires -UserMayNotChangePassword -Description 'KienzleDoku WSL2-Dienst'
        $sid=$user.SID.Value
        Safe-Dir $base
        Protect $base $sid
        $null=New-Item $reg -Force
        Set-ItemProperty $reg Root $base
        Set-ItemProperty $reg Sid $sid
    }
    foreach($part in 'Config','Logs','Modelle','Temp','WSL'){
        $path=Join-Path $base $part
        Safe-Dir $path
        Protect $path $sid M -ReadUser:($part -in @('Logs','Modelle'))
    }
    $cfg=Read-Json "$state\pending-install.json"
    $pendingMarker="$base\Config\setup-firewall-pending.json"
    if(($installed.Ready -or (Test-Path -LiteralPath $pendingMarker)) -and $installed.OwnerSid -and $installed.OwnerSid -ne $OwnerSid){
        throw 'Für die Übernahme der bisherigen persönlichen Einstellungen das ursprüngliche Installationskonto verwenden.'
    }
    $cfg.StateDirectory="$base\Config";$cfg.CacheDirectory="$base\Modelle";$cfg.InstallDirectory=$base
    $cfg.Sources=@("$base\Temp\Import")
    $cfg.Base=$base
    $cfg.AdminRetryId=$Id
    $save="$base\Config\service.json"
    $before=$null
    if(Test-Path $save){$before=Read-Json $save}
    $marker="$base\Config\setup-completed.json"
    $key=Get-KdServiceKey $cfg $server $ui
    $evidence=if($installed.Ready){$marker}else{$pendingMarker}
    $reuse=$ui.resume_attempt -and $current -and $before -and !$cfg.ForceModelVerification -and
        (Test-KdCompleted $evidence $key $OwnerSid (Get-FileHash -LiteralPath $save).Hash)
    if($reuse){
        try{
            $reuse=($key -eq (Get-KdServiceKey $cfg "$base\Server" $ui))
            if($cfg.Commander -and !(Test-Path -LiteralPath "$base\Config\client.token" -PathType Leaf)){$reuse=$false}
            if($current.Status -notin @('Running','StartPending')){
                # Do not keep retrying a broken service installation indefinitely.
                $reuse=$false
            }
        }catch{$reuse=$false}
    }
    if($reuse){
        Set-KdStage 'firewall'
        Initialize-KdServicePorts $cfg $before
        $firewall=New-KdFirewallPlan @(Get-KdFirewallPorts $cfg) @(Get-KdFirewallPorts $before) $cfg.ModuleAddress
        $script:firewallWarning=$firewall.Warning
        Set-KdStage 'service'
        Invoke-KdWait {
            $r=Read-Json "$base\Logs\service.json"
            if(!$r.Ready -or $r.Request -ne $before.AdminRetryId -or (Get-Service $svc).Status -ne 'Running'){throw 'Windows-Dienst noch nicht bereit.'}
        } 'Dienststart' 180
        $script:completed+=@('windows','service')
        Set-KdStage 'firewall'
        try{
            Set-KdModuleFirewall $firewall
            Set-KdModuleFirewall $firewall -Retire
            Assert-KdModuleFirewall $firewall
        }catch{
            $cause=$_
            $undo=@(Undo-KdModuleFirewall $firewall)
            if($undo.Count){throw ($cause.Exception.Message+"`r`n"+($undo -join "`r`n"))}
            if(!$installed.Ready){throw ($cause.Exception.Message+' Die Firewallprüfung ist noch offen. Der lokale Dienst wurde nicht beendet.')}
            throw $cause
        }
        if(!$installed.Ready){Complete-KdService}else{$script:completed+=@('firewall')}
        Finish-KdNetwork
        return
    }
    $backup="$base\Backup-$Id"
    Safe-Dir $backup
    Protect $backup
    $newCfg="$base\Config\provision.json"
    $cfg.TokenFile=''
    Write-Json $newCfg $cfg
    Network Features $newCfg
    Set-KdStage 'firewall'
    Initialize-KdServicePorts $cfg $before
    $firewall=New-KdFirewallPlan -Ports @(Get-KdFirewallPorts $cfg) -PreviousPorts @(Get-KdFirewallPorts $before) -Address $cfg.ModuleAddress
    $script:firewallWarning=$firewall.Warning
    $started=$current -and $current.Status -eq 'Running'
    $bin="$base\Server"
    $hostPath="$bin\KienzleDokuService.exe"
    $script:completed+=@('windows')
    Set-KdStage 'service'
    $isNew=!$current
    $legacy=$null
    $attemptedStart=$false
    $legacyMarker="$base\Config\network-owned.json"
    $checkingEffectiveRules=$false
    try{
        if($current){Stop-Service $svc -ErrorAction Stop;Set-Service $svc -StartupType Manual}
        if(Test-Path $bin){Check-Path $bin;Move-Item $bin "$backup\Server"}
        Copy-Item -LiteralPath $server -Destination $bin -Recurse
        Protect $bin $sid
        foreach($file in 'service.json','hf.token','remote-llm.token','remote-diar.token','installer-commander.token','client.token','network-owned.json','module-plan.json'){
            if(Test-Path "$base\Config\$file"){Copy-Item "$base\Config\$file" $backup}
        }
        foreach($field in @(@('TokenFile','hf.token'),@('CommanderTokenFile','installer-commander.token'),@('RemoteLlmTokenFile','remote-llm.token'),@('RemoteDiarTokenFile','remote-diar.token'))){
            $file=$field[1]
            $cfg.($field[0])="$base\Config\$file"
            if(Test-Path "$state\$file"){[IO.File]::WriteAllBytes("$base\Config\$file",[IO.File]::ReadAllBytes("$state\$file"))}
        }
        if($ui.legacy_disk -and !(Test-Path "$base\WSL\ext4.vhdx")){
            $old=Get-Item -LiteralPath $ui.legacy_disk
            if($old.Name -ne 'ext4.vhdx' -or $old.PSIsContainer -or $old.FullName.StartsWith('\\')){throw 'Unzulässige WSL-Migrationsquelle.'}
            Check-Path $old.FullName
            if((Get-PSDrive $base.Substring(0,1)).Free -lt ($old.Length+6GB)){throw 'Für die gesicherte Migration fehlt Speicherplatz auf dem Ziellaufwerk.'}
            $copy="$base\WSL\migration.vhdx"
            Copy-Item -LiteralPath $old.FullName -Destination $copy -Force
            if((Get-FileHash $copy).Hash -ne (Get-FileHash -LiteralPath $old.FullName).Hash){throw 'Prüfsumme der WSL-Migrationskopie stimmt nicht.'}
            Move-Item $copy "$base\WSL\ext4.vhdx"
        }
        if($cfg.Commander -and (Test-Path "$state\Import-$Id")){
            Safe-Dir "$base\Temp\Import"
            foreach($entry in @(Get-RequiredFiles $server $cfg.Models $cfg)){
                $from=Get-ContainedPath "$state\Import-$Id" $entry.path
                if(Test-Path -LiteralPath $from){
                    $to=Get-ContainedPath "$base\Temp\Import" $entry.path
                    Safe-Dir (Split-Path $to -Parent)
                    Copy-Item -LiteralPath $from -Destination $to -Force
                }
            }
        }
        if(($isNew -or $ui.legacy_disk) -and (Test-Path "$state\network-owned.json") -and !(Test-Path $legacyMarker)){
            Copy-Item "$state\network-owned.json" $legacyMarker
        }
        Write-Json $save $cfg
        Write-Json "$base\Config\module-plan.json" @{install=$ui.modules;changes=$ui.role_actions.services;pins=@($ui.service_pins | Where-Object {$_})}
        Write-Json "$base\Config\module-secrets.json" $ui.module_secrets
        if($isNew){
            if(!$secret){
                $secret=ConvertTo-SecureString ('K!5a'+[guid]::NewGuid().ToString('N')+[guid]::NewGuid().ToString('N')) -AsPlainText -Force
                Set-LocalUser -Name $acct -Password $secret
            }
            & $hostPath --grant-service $sid
            if($LASTEXITCODE){throw 'Das Recht zur Dienstanmeldung konnte nicht eingerichtet werden.'}
            $cred=New-Object Management.Automation.PSCredential(".\$acct",$secret)
            $null=New-Service -Name $svc -BinaryPathName ('"'+$hostPath+'"') -DisplayName 'KienzleDoku Server' -Credential $cred -StartupType Manual
        }
        Remove-Item "$base\Logs\service.json" -ErrorAction SilentlyContinue
        [IO.File]::WriteAllText("$base\Config\setup.request",$Id)
        Set-KdStage 'firewall'
        if(!$cfg.Commander -or ($cfg.PSObject.Properties['DirectCommanderAddress'] -and
           ($cfg.DirectCommanderAddress -or $cfg.NetworkMode -eq 'local'))){
            $legacy=Get-KdLegacyBinding $legacyMarker $cfg.DirectCommanderAddress
            Remove-KdLegacyBinding $legacy
            if($cfg.DirectCommanderAddress -and (Test-KdListener $cfg.DirectCommanderAddress)){
                throw 'Ein anderer Windows-Dienst belegt TCP 8185 auf der gewählten IP. Der Dienst bleibt unverändert.'
            }
        }
        Set-KdModuleFirewall $firewall
        Set-KdStage 'service'
        $attemptedStart=$true
        Start-Service $svc
        $deadline=(Get-Date).AddHours(24)
        do{
            Start-Sleep -Seconds 2
            if(Test-Path "$base\Logs\service.json"){
                $result=Read-Json "$base\Logs\service.json"
                if(!$result.Ready){throw $result.Message}
                if($result.Request -eq $Id){break}
            }
            if((Get-Service $svc).Status -eq 'Stopped' -or (Get-Date) -gt $deadline){throw "Dienst nicht bereit. Bitte $base\Logs\service.log prüfen."}
        }while($true)
        $script:completed+=@('service')
        Set-KdStage 'firewall'
        Set-KdModuleFirewall $firewall -Retire
        $checkingEffectiveRules=$true
        Assert-KdModuleFirewall $firewall
        $checkingEffectiveRules=$false
        if($legacy){Remove-Item -LiteralPath $legacyMarker -Force}
        Complete-KdService
    }catch{
        $cause=$_
        # Close a direct LAN listener before rolling back its firewall scope.
        if($attemptedStart -and $cfg.DirectCommanderAddress){
            try{Stop-Service $svc -ErrorAction Stop}
            catch{throw ($cause.Exception.Message+' Der Dienst konnte vor der Rücknahme nicht gestoppt werden. Dienst und Freigaben prüfen.')}
        }
        $rollbackErrors=@(Undo-KdModuleFirewall $firewall)
        if($checkingEffectiveRules -and !$rollbackErrors.Count -and (Save-KdLocalRetry)){
            throw ($cause.Exception.Message+' Commander ist lokal erreichbar. Die neuen Freigaben wurden zurückgenommen. Bitte den Firewall-Schritt erneut versuchen. Der automatische Start bleibt bis dahin aus.')
        }
        if(!$cfg.DirectCommanderAddress){Stop-Service $svc -ErrorAction SilentlyContinue}
        Remove-Item "$base\Config\setup.request" -ErrorAction SilentlyContinue
        if($isNew){Set-Service $svc -StartupType Manual -ErrorAction SilentlyContinue}
        if($legacy){
            try{
                if(!(Test-Path $legacyMarker)){Write-Json $legacyMarker @{Address=$legacy.Address;Port=8185;FirewallProfile='Any'}}
                Restore-KdLegacyBinding $legacy
            }catch{$rollbackErrors+=@("Alte Freigabe auf TCP 8185 prüfen. "+$_.Exception.Message)}
        }
        if($before -and (Test-Path "$backup\Server")){
            Move-Item $bin "$backup\Failed"
            Move-Item "$backup\Server" $bin
            Get-ChildItem $backup -File |Copy-Item -Destination "$base\Config" -Force
            Set-Service $svc -StartupType Automatic
            if($started){Start-Service $svc}
        }
        if($rollbackErrors.Count){throw ($cause.Exception.Message+"`r`n"+($rollbackErrors -join "`r`n"))}
        throw $cause
    }finally{
        Remove-Item "$base\Config\module-secrets.json" -Force -ErrorAction SilentlyContinue
    }
    # LAN is a separately retryable step outside the service rollback.
    Finish-KdNetwork
}
$lock=New-Object Threading.Mutex($false,'Global\KienzleDokuSetup20')
$held=$false
$script:firewallWarning=''
$script:KdFirewallChecks=@{}
$script:completed=@()
$script:stage='windows'
try {
    . (Join-Path $server 'windows\ModuleFirewall.ps1')
    . (Join-Path $server 'windows\CommanderNetwork.ps1')
    . (Join-Path $server 'windows\SetupProgress.ps1')
    try{$held=$lock.WaitOne(0)}catch [Threading.AbandonedMutexException]{$held=$true}
    if(!$held){throw 'Ein anderer Installer arbeitet bereits.'}
    Safe-Dir $public
    # Inherit read/execute only for users. Administrators own the protected directory.
    $acl=New-Object Security.AccessControl.DirectorySecurity
    $acl.SetSecurityDescriptorSddlForm('O:BAG:BAD:P(A;OICI;FA;;;BA)(A;OICI;FA;;;SY)(A;OICI;FRFX;;;BU)')
    Set-Acl -LiteralPath $public -AclObject $acl
    $reply=Join-Path $public $Id
    if(Test-Path $reply){throw 'Ungültige Vorgangskennung.'}
    Safe-Dir $reply
    Protect $reply -ReadUser
    $ui=Read-Json $Request
    if($ui.services.Count -and $ui.mode -eq 'server'){
        $precheck=@{t2med=@{target=$ui.t2med_url;cdn_port=$ui.cdn_port;ca_file=''};changes=@();reviewed_revision=[string]$ui.review_revision}
        if($ui.approved_pins){$precheck.pins=@($ui.approved_pins)}
        $null=Machine-Command "$PSScriptRoot\client\kienzleconnect.exe" '--suite-plan' $precheck
    }
    if($ui.mode -ne 'client'){Install-Service}
    if($ui.mode -ne 'server'){
        Set-KdStage 'workstation'
        Setup-Workstation
        $script:completed+=@('workstation')
    }
    Set-KdStage 'desktop'
    Write-Json "$reply\result.json" @{ok=$true;completed=$script:completed;firewall_checks=@($script:KdFirewallChecks.Values);firewall_warning=$script:firewallWarning}
}catch{
    if($reply){Write-Json "$reply\result.json" @{ok=$false;stage=$script:stage;firewall_checks=@($script:KdFirewallChecks.Values);completed=$script:completed;error=$_.Exception.Message;line=$_.InvocationInfo.ScriptLineNumber}}
    exit 1
}finally{if($held){$lock.ReleaseMutex()};$lock.Dispose()}

