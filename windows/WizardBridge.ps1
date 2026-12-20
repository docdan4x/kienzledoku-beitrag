param([ValidateSet('Inspect','Install','Uninstall')][string]$Action='Inspect',[string]$InputPath,[string]$ProgressPath,[string]$ResultPath)
$ErrorActionPreference='Stop'
[Console]::OutputEncoding=New-Object Text.UTF8Encoding($false)
$root=$PSScriptRoot
$serverRoot=Join-Path $root 'server'
if(!(Test-Path $serverRoot)){$serverRoot=Join-Path (Split-Path $root -Parent) 'server-windows'}
Import-Module (Join-Path $serverRoot 'windows/Core.psm1') -Force
Import-Module (Join-Path $root 'WizardConfig.psm1') -Force
. (Join-Path $root 'SetupUninstall.ps1')
. (Join-Path $serverRoot 'windows/WizardError.ps1')
$script:installStep='Vorhandene Installation prüfen'
function Report([string]$Message,[int]$Percent,$Extra=@{}){
    $script:installStep=$Message
    $status=@{message=$Message;progress=$Percent}
    foreach($key in $Extra.Keys){$status[$key]=$Extra[$key]}
    Write-Json $ProgressPath $status
}
function Save-Secret([string]$Path,[string]$Value){
    if(!(Test-Path -LiteralPath $Path)){[IO.File]::WriteAllText($Path,'')}
    Set-PrivateFile $Path
    [IO.File]::WriteAllText($Path,$Value,(New-Object Text.UTF8Encoding($false)))
}
function Run-Engine([string]$Operation,[string]$Config,$Options=@()){
    $arguments=@('-NoProfile','-NonInteractive','-ExecutionPolicy','Bypass','-File',(Join-Path $serverRoot 'windows/Engine.ps1'),'-Action',$Operation,'-ConfigPath',$Config)+$Options
    $info=New-Object Diagnostics.ProcessStartInfo
    $info.FileName=Join-Path $env:windir 'System32/WindowsPowerShell/v1.0/powershell.exe'
    $info.Arguments=ConvertTo-NativeArguments $arguments;$info.UseShellExecute=$false;$info.CreateNoWindow=$true
    $info.RedirectStandardError=$true
    $process=[Diagnostics.Process]::Start($info)
    try {
        $errorOutput=$process.StandardError.ReadToEndAsync()
        $process.WaitForExit()
        $code=$process.ExitCode
        $stderr=$errorOutput.GetAwaiter().GetResult().Trim()
    } finally { $process.Dispose() }
    $engineStatus=$null
    $statusPath=Join-Path $env:LOCALAPPDATA 'kienzledoku-server/progress.json'
    if([IO.File]::Exists($statusPath)){
        try { $engineStatus=Read-Json $statusPath } catch { Write-Verbose 'Serverstatus konnte nicht gelesen werden.' }
    }
    $outcome=Get-OperationResult $engineStatus $code
    if($outcome.Success){return}
    if($Operation -eq 'Install' -and $outcome.RestartRequired){
        # Register shared tools before the temporary setup package disappears.
        Install-KienzledokuMaintenance
    }
    $message=$outcome.Message
    if($stderr){$message+="`r`n`r`nFehlermeldung des Serverprozesses:`r`n"+$stderr}
    throw $message
}
$held=$false;$mutex=$null
try {
    $components=Get-KienzledokuComponents
    $previous=$null
    if($components.ServerConfig){$previous=Read-Json $components.ServerConfig}
    if($Action -eq 'Inspect'){
        $hw=$null;try{$hw=Get-Hardware}catch{}
        # Configuration has file references, never embedded access tokens.
        $ws=$null;$inv=$null
        $wsFile=Join-Path $env:LOCALAPPDATA 'kienzledoku-server\workstation.json'
        if(Test-Path $wsFile){$ws=Read-Json $wsFile}
        if($previous.Base -and (Test-Path "$($previous.Base)\Logs\models.json")){$inv=Read-Json "$($previous.Base)\Logs\models.json"}
        $listeners=$null
        if($hw){
            try{
                $listeners=@(Get-NetTCPConnection -State Listen -ErrorAction Stop | Select-Object LocalAddress,LocalPort)
            }catch{}
        }
        @{hardware=$hw;listeners=$listeners;workstation=$ws;inventory=$inv;previous=$previous;client=$components.ClientInstalled}|ConvertTo-Json -Depth 24 -Compress
        exit 0
    }
    $mutex=New-Object Threading.Mutex($false,'Local\kienzledoku-desktop-setup')
    try{$held=$mutex.WaitOne(0)}catch [Threading.AbandonedMutexException]{$held=$true}
    if(!$held){throw 'Ein anderer Kienzledoku-Installer läuft bereits.'}
    Set-PrivateFile $InputPath
    $ui=Read-Json $InputPath
    Assert-KienzledokuClosed $components.Client
    if($Action -eq 'Uninstall'){
        Report 'Gewählte Komponenten werden entfernt.' 10
        if($ui.remove_server -and $components.ServerConfig){
            Assert-KienzledokuPath $components.ServerConfig
            if(!$previous.Base -and [IO.Path]::GetFullPath($components.ServerConfig) -ne [IO.Path]::GetFullPath((Join-Path $previous.InstallDirectory 'config.json'))){throw 'Unbekannter Serverpfad.'}
            if([IO.Path]::GetFullPath($previous.StateDirectory) -ne [IO.Path]::GetFullPath((Join-Path $env:LOCALAPPDATA 'kienzledoku-server'))){throw 'Unbekannter Server-Einstellungspfad.'}
            Assert-KienzledokuPath $previous.InstallDirectory;Assert-KienzledokuPath $previous.StateDirectory
            $options=@();if($ui.remove_models){$options+='-RemoveModels'};if($ui.remove_settings){$options+='-RemoveSettings'}
            if($previous.Base){
                $a=ConvertTo-NativeArguments @('-NoProfile','-ExecutionPolicy','Bypass','-File',"$serverRoot\windows\RemoveService.ps1")
                $job=Start-Process "$env:windir\System32\WindowsPowerShell\v1.0\powershell.exe" -Verb RunAs -ArgumentList $a -PassThru -Wait
                if($job.ExitCode){throw 'Der Dienst konnte nicht stillgelegt werden.'}
            }else{Run-Engine 'Uninstall' $components.ServerConfig $options}
        }
        if($ui.remove_client){Remove-KienzledokuClient $components.Client -RemoveSettings:$ui.remove_settings}
        Complete-KienzledokuUninstall $components $ui.remove_server $ui.remove_models
        Write-Json $ResultPath @{done=$true;message='Gewählte Komponenten entfernt. Andere WSL-Umgebungen bleiben unverändert.'}
        exit 0
    }
    $state=Join-Path $env:LOCALAPPDATA 'kienzledoku-server'
    $hasServer=$ui.mode -ne 'client'
    $hasClient=$ui.mode -ne 'server' -and $ui.record
    $id=[guid]::NewGuid().ToString('N')
    $reply=Join-Path $env:ProgramData "KienzleDoku\$id"
    $sid=[Security.Principal.WindowsIdentity]::GetCurrent().User.Value
    $null=[IO.Directory]::CreateDirectory($state)
    $req=Join-Path $state "$id.json"
    $importRoot=Join-Path $state ("Import-"+$id)
    $pending=Join-Path $state 'pending-install.json'
    $oldRunning=$false
    $previousPath=$components.ServerConfig
    $backup=Join-Path $state "Sicherung-$id"
    $ui|Add-Member -NotePropertyName legacy_disk -NotePropertyValue ''
    if($ui.role_actions.workstations.record -eq 'remove'){Assert-KienzledokuClosed $components.Client}
    if($hasClient){
        . (Join-Path $root 'client/ClientRuntime.ps1')
        Initialize-ClientRuntime (Join-Path $root 'client') {param($Message) Report $Message 1}
    }
    try{
        if($hasServer){
            Report 'Windows und bisherige Installation prüfen.' 2
            $hw=Get-Hardware
            if($hw.Build -lt 22000 -or $hw.Architecture -ne 'AMD64'){throw 'Lokaler Server benötigt Windows 11 x64.'}
            if($ui.commander){
                $cfg=New-WizardServerConfig $ui $previous $hw $state (Get-InstallerVersion) (Get-Catalog $serverRoot)
            }else{
                $cfg=[pscustomobject]@{Version='2.1.6';Models=@();ServerRole='llm';StateDirectory=$state;InstallDirectory=$ui.install_directory;CacheDirectory=$ui.cache_directory;Sources=@();NetworkMode='local';NetworkRemove=$false;TokenFile='';RemoteLlmTokenFile='';RemoteDiarTokenFile='';CommanderTokenFile='';WslRamGiB=[Math]::Max(4,[Math]::Min(16,[int]($hw.RamBytes/1GB)-4));VerifyModelFiles=$true;CleanupModelStaging=$false}
            }
            $services=@{}
            if($previous.Services){foreach($p in $previous.Services.PSObject.Properties){$services[$p.Name]=$p.Value}}
            foreach($p in $ui.modules.server.PSObject.Properties){$services[$p.Name]=$p.Value}
            $disabled=@($previous.DisabledServices|Where-Object{$_ -and $_ -notin @($ui.services)})
            $configure=$ui.services.Count -gt 0
            foreach($change in $ui.role_actions.services.PSObject.Properties){
                if($change.Value -eq 'keep'){continue}
                $configure=$true
                $disabled=@($disabled|Where-Object{$_ -ne $change.Name})
                if($change.Value -eq 'remove'){$services.Remove($change.Name)}
                elseif($change.Value -eq 'disable'){$disabled+=$change.Name}
            }
            # A retained 1.6.3 installation still uses the system Apache.
            $privateApache=$services.ContainsKey('befundwand') -and (
                $ui.services -contains 'befundwand' -or
                ($previous -and $previous.PSObject.Properties['BefundwandPrivateApache'] -and $previous.BefundwandPrivateApache)
            )
            $extras=@{ResumeSetup=[bool]$ui.resume_attempt;BefundwandPrivateApache=$privateApache;DisabledServices=$disabled;T2medTarget=$ui.t2med_url;CdnPort=$ui.cdn_port;Base=$ui.install_directory;Commander=$ui.commander;KeepDownloads=$ui.keep_downloads;ModulePorts=@($ui.ports);ModuleAddress=$ui.listen_host;Services=$services;ConfigureModules=$configure;AdminRetryId=$id;CleanupIds=@($ui.cleanup_models)}
            foreach($k in $extras.Keys){$cfg|Add-Member -NotePropertyName $k -NotePropertyValue $extras[$k] -Force}
            $null=[IO.Directory]::CreateDirectory($backup)
            if($previousPath){Copy-Item -LiteralPath $previousPath -Destination "$backup\previous.json";Set-PrivateFile "$backup\previous.json"}
            foreach($file in 'hf.token','installer-commander.token','remote-llm.token','remote-diar.token','client.token','pending-install.json'){
                if(Test-Path "$state\$file"){Copy-Item "$state\$file" $backup;Set-PrivateFile "$backup\$file"}
            }
            if($ui.commander){
                Initialize-ModelVerificationCache "$state\archiv-checks.json"
                Save-Secret $cfg.TokenFile $ui.hf_token
                Save-Secret $cfg.RemoteLlmTokenFile $ui.remote_llm_token
                Save-Secret $cfg.RemoteDiarTokenFile $ui.remote_diar_token
                Save-Secret $cfg.CommanderTokenFile $ui.server_token
                $cfg.VerifyModelFiles=$true
                Report 'Vorhandene Archive auf diesem Rechner und im Netzwerk prüfen.' 3
                foreach($entry in @(Get-RequiredFiles $serverRoot $cfg.Models $cfg)){
                    $source=Find-ModelFile @($cfg.Sources) $entry -Full
                    if($source){
                        $to=Get-ContainedPath $importRoot $entry.path
                        $null=[IO.Directory]::CreateDirectory((Split-Path $to -Parent))
                        if(!(Test-ModelFile $to $entry -Full)){
                            if(Test-Path -LiteralPath $to){throw 'Abweichende Datei in der Importablage. Bitte Modellquelle prüfen.'}
                            try{$null=New-Item -ItemType HardLink -Path $to -Target $source -ErrorAction Stop}
                            catch{Copy-Item -LiteralPath $source -Destination $to}
                        }
                    }
                }
            }
            Write-Json $pending $cfg;Set-PrivateFile $pending
            $machine=Get-ItemProperty 'HKLM:\SOFTWARE\KienzleDoku\Server' -ErrorAction SilentlyContinue
            if(!$machine.Ready){
                foreach($key in @(Get-ChildItem 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Lxss' -ErrorAction SilentlyContinue)){
                    $distro=Get-ItemProperty $key.PSPath
                    if($distro.DistributionName -ne 'kienzledoku-server'){continue}
                    if(!$ui.commander){throw 'Bestehenden Commander für die Migration mit auswählen.'}
                    $wsl=Get-WslExecutable
                    $argsWsl=@('--distribution','kienzledoku-server','--user','root','--exec')
                    & $wsl @argsWsl test -f /etc/kienzledoku-server/windows-installer-owned
                    if($LASTEXITCODE){throw 'WSL-Instanz ohne KienzleDoku-Eigentumsnachweis. Keine Übernahme.'}
                    Report 'Bisherigen Server kontrolliert beenden und WSL-Datenträger sichern.' 4
                    $path=[Environment]::ExpandEnvironmentVariables($distro.BasePath) -replace '^\\\\\?\\',''
                    $disk=Join-Path $path 'ext4.vhdx'
                    if(!(Test-Path -LiteralPath $disk)){throw 'Virtuelle Festplatte der bisherigen Installation fehlt.'}
                    & $wsl @argsWsl systemctl is-active --quiet kienzledoku-commander.service
                    $oldRunning=$LASTEXITCODE -eq 0
                    if($oldRunning){
                        & $wsl @argsWsl python3 /opt/kienzledoku-server/installer/control.py stop
                        if($LASTEXITCODE){throw 'Bisheriger Server konnte nicht beendet werden.'}
                    }
                    & $wsl --terminate kienzledoku-server
                    if($LASTEXITCODE){throw 'WSL-Datenträger noch in Verwendung.'}
                    $ui.legacy_disk=$disk
                }
            }
        }
        Save-Secret $req ($ui|ConvertTo-Json -Depth 24 -Compress)
        $argsAdmin=ConvertTo-NativeArguments @('-NoLogo','-NonInteractive','-NoProfile','-ExecutionPolicy','Bypass','-File',"$root\Admin.ps1",'-Request',$req,'-OwnerSid',$sid,'-Id',$id)
        Report 'Administratorfreigabe für die ausgewählten Komponenten.' 5
        $proc=Start-Process -FilePath "$env:windir\System32\WindowsPowerShell\v1.0\powershell.exe" -Verb RunAs -ArgumentList $argsAdmin -PassThru -WindowStyle Hidden
        if($hasServer){Report 'Windows-Dienst einrichten. Die erste Einrichtung kann länger dauern.' 6 @{engine_progress="$($cfg.Base)\Logs\progress.json";step_path="$reply\step.json"}}else{Report 'Arbeitsplatz einrichten.' 40 @{step_path="$reply\step.json"}}
        $proc.WaitForExit()
        if(!(Test-Path "$reply\result.json")){throw "Systemeinrichtung beendet (Code $($proc.ExitCode)). Administratorrechte und Ereignisanzeige prüfen."}
        $result=Read-Json "$reply\result.json"
        if(!$result.ok){throw "Systemeinrichtung, Zeile $($result.line) • $($result.error)"}
    }catch{
        $failure=$_
        $service=Get-Service KienzleDoku -ErrorAction SilentlyContinue
        if($hasServer -and (!$service -or $service.Status -ne 'Running')){
            foreach($file in 'hf.token','installer-commander.token','remote-llm.token','remote-diar.token','client.token','pending-install.json'){
                if(Test-Path "$backup\$file"){Save-Secret "$state\$file" ([IO.File]::ReadAllText("$backup\$file"))}
            }
            if($oldRunning){
                & $wsl @argsWsl python3 /opt/kienzledoku-server/installer/control.py start
                if(!$LASTEXITCODE){Start-Process -FilePath $wsl -ArgumentList '--distribution kienzledoku-server --user root --exec python3 /opt/kienzledoku-server/installer/keep_alive.py' -WindowStyle Hidden}
                else{throw "Alten Server über das bisherige Startmenü erneut starten. $($failure.Exception.Message)"}
            }
        }
        throw $failure
    }finally{
        Remove-Item -LiteralPath $req -Force -ErrorAction SilentlyContinue
        if(Test-Path $importRoot){Remove-Item -LiteralPath $importRoot -Recurse -Force}
    }
    Report 'Anwendungen und Startmenü einrichten.' 97 @{stage='desktop';completed=@($result.completed)}
    $shell=New-Object -ComObject WScript.Shell
    $menu=[Environment]::GetFolderPath('Programs')
    function Menu-Link($name,$exe,$arguments){
        $link=$shell.CreateShortcut((Join-Path $menu ($name+'.lnk')))
        $link.TargetPath=$exe;$link.Arguments=$arguments;$link.WorkingDirectory=Split-Path $exe -Parent;$link.Save()
    }
    if($hasServer){
        if($ui.legacy_disk){
            $legacy=Join-Path $menu 'kienzledoku Server'
            if(Test-Path $legacy){
                foreach($shortcut in @(Get-ChildItem -LiteralPath $legacy -Filter '*.lnk' -File)){
                    $link=$shell.CreateShortcut($shortcut.FullName)
                    if($link.Arguments -match '(?i)\\app\\windows\\(Control|Wizard)\.ps1'){
                        Move-Item -LiteralPath $shortcut.FullName -Destination $backup
                    }
                }
            }
        }
        if($ui.commander){Save-Secret "$state\client.token" ([IO.File]::ReadAllText("$reply\client.token"))}
        Write-Json "$state\service.json" $cfg;Set-PrivateFile "$state\service.json"
        Remove-Item -LiteralPath $pending -Force
        Remove-ItemProperty 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Run' -Name 'kienzledoku Server' -ErrorAction SilentlyContinue
        if(Test-Path "$reply\client.token"){Remove-Item "$reply\client.token" -Force -ErrorAction SilentlyContinue}
        Menu-Link 'KienzleDoku Server – Dienste' "$env:windir\System32\mmc.exe" 'services.msc'
        Menu-Link 'KienzleDoku Server – Protokolle' "$env:windir\explorer.exe" (Join-Path $cfg.Base "Logs")
    }
    if($hasClient){
        Report 'Record und Python installieren und Sprachaktivität prüfen.' 97
        & (Join-Path $root 'client/install.ps1') -NoOpen -WizardConfig $InputPath
    }
    if($ui.mode -ne 'server'){
        $connect="$env:ProgramFiles\KienzleDoku Connect\kienzleconnect.exe"
        $key='HKCU:\Software\Classes\kienzledoku'
        $null=New-Item $key -Force
        Set-Item $key -Value 'URL:KienzleDoku Connect'
        $null=New-ItemProperty $key -Name 'URL Protocol' -Value '' -PropertyType String -Force
        $null=New-Item "$key\shell\open\command" -Force
        Set-Item "$key\shell\open\command" -Value ('"'+$connect+'" "%1"')
        if((Get-Item "$key\shell\open\command").GetValue('') -cne ('"'+$connect+'" "%1"')){throw 'T2med-Protokoll konnte nicht für dieses Windows-Konto eingerichtet werden.'}
        Menu-Link 'KienzleDoku Connect' $connect '--settings'
        Menu-Link 'KienzleDoku Modulverwaltung' $connect '--settings'
        if($ui.sms){
            # Check from the original desktop token after the privileged operation.
            foreach($file in 'kienzledoku-sms.exe','desktop.py','browser_setup.py','settings.html'){
                try{
                    $stream=[IO.File]::OpenRead((Join-Path "$env:ProgramFiles\KienzleDoku SMS" $file))
                    $stream.Dispose()
                }catch{throw 'Das Arbeitsplatzkonto kann die SMS-Programmdateien nicht lesen. Bitte Windows-Berechtigungen prüfen.'}
            }
            Menu-Link 'KienzleDoku SMS' "$env:ProgramFiles\KienzleDoku SMS\kienzledoku-sms.exe" '--settings'}
        if($ui.diktat){
            $dest=Join-Path $env:LOCALAPPDATA 'Programs\KienzleDoku Diktat'
            Assert-KienzledokuPath $dest
            Expand-Archive "$root\modules\diktat.zip" $dest -Force
            Menu-Link 'KienzleDoku Diktat' "$dest\KienzleDoku Diktat.exe" ''
        }
        $actions=$ui.role_actions.workstations
        if($actions.record -eq 'remove'){Remove-KienzledokuClient $components.Client}
        foreach($item in @('sms','diktat')){
            if($actions.$item -ne 'remove'){continue}
            $label=if($item -eq 'sms'){'SMS'}else{'Diktat'}
            $shortcut=Join-Path $menu "KienzleDoku $label.lnk"
            $target=if($item -eq 'sms'){"$env:ProgramFiles\KienzleDoku SMS\kienzledoku-sms.exe"}else{"$env:LOCALAPPDATA\Programs\KienzleDoku Diktat\KienzleDoku Diktat.exe"}
            if((Test-Path -LiteralPath $shortcut) -and $shell.CreateShortcut($shortcut).TargetPath -eq $target){Remove-Item -LiteralPath $shortcut}
            if($item -eq 'diktat'){
                $dest=Split-Path $target -Parent
                Assert-KienzledokuTree $dest
                # Only remove files listed in the supplied archive. Preserve local data.
                Add-Type -AssemblyName System.IO.Compression.FileSystem
                $zip=[IO.Compression.ZipFile]::OpenRead("$root\modules\diktat.zip")
                try{
                    foreach($entry in $zip.Entries){
                        if(!$entry.Name){continue}
                        $path=[IO.Path]::GetFullPath((Join-Path $dest $entry.FullName))
                        if(!$path.StartsWith($dest+'\',[StringComparison]::OrdinalIgnoreCase)){throw 'Ungültiger Diktat-Pfad.'}
                        if(Test-Path -LiteralPath $path -PathType Leaf){Remove-Item -LiteralPath $path}
                    }
                }finally{$zip.Dispose()}
            }
        }
        $active=@($ui.workstations)+@($ui.kept_workstations|Where-Object{$_})
        Write-Json "$state\workstation.json" @{record=($ui.record -or $ui.keep_record);diktat=($ui.diktat -or $ui.keep_diktat);sms=($ui.sms -or $ui.keep_sms);disabled=@($ui.disabled_workstations);workstations=$active;urls=$ui.module_urls;cdn_port=$ui.cdn_port;ca_file=$ui.ca_file;settings=(@{workstation=$(if($ui.module_options.workstation){$ui.module_options.workstation}else{@{}})}|ConvertTo-Json -Depth 20 -Compress)}
        Set-PrivateFile "$state\workstation.json"
    }
    Report 'Startmenü einrichten.' 99
    Install-KienzledokuMaintenance -WithBench:$ui.bench
    if(!$ui.bench -and $ui.role_actions.workstations.record -eq 'remove' -and (!$previous -or $previous.Commander -eq $false)){
        Remove-KienzleBench $menu
    }

    $outcome=@{done=$true;firewall_checks=@($result.firewall_checks);client_installed=$hasClient;message='Installation abgeschlossen';commander_url=$ui.commander_url;launch_url='';server_token=''}
    if($hasServer -and $result.firewall_warning){$outcome.firewall_warning=$result.firewall_warning}
    if($hasServer -and $ui.commander){
        $outcome.commander_url='http://127.0.0.1:8185'
        if($ui.network -eq 'lan'){$outcome.commander_url='http://'+$ui.listen_host+':8185'}
        if($ui.auth_enabled){$outcome.server_token=([IO.File]::ReadAllText((Join-Path $state 'client.token'))).Trim()}
    }
    if($hasClient){
        $scheme=if($ui.connection_mode -eq 'connect'){'kienzledoku'}else{'kienzledoku-record'}
        $outcome.launch_url=$scheme+'://record?kontextId=${kontextId}&fhirBasisUrl=${fhirBasisUrl}&oAuthToken=${oAuthToken}'
    }
    Write-Json $ResultPath $outcome;Set-PrivateFile $ResultPath
} catch {
    $failure=$_
    if($ResultPath){
        $secrets=@(if($ui){foreach($name in @('hf_token','server_token','remote_llm_token','remote_diar_token','commander_token','prompt')){if($ui.PSObject.Properties[$name]){$ui.$name}}})
        $report=New-WizardDiagnostic $failure $script:installStep (Get-InstallerVersion) $secrets
        $message=$report.Message
        if($failure.FullyQualifiedErrorId -like 'InvokeMethodOnNull*'){
            $message="Beim Schritt »$script:installStep« fehlt ein erwarteter Wert. Bitte die Fehlerdetails kopieren."
        }
        $step=if($reply -and (Test-Path -LiteralPath "$reply\step.json")){Read-Json "$reply\step.json"}
        Write-Json $ResultPath @{done=$false;error=$message;firewall_checks=@($result.firewall_checks);details=$report.Details;stage=$step.stage;completed=$step.completed}
    }
    exit 1
} finally {if($held){$mutex.ReleaseMutex()};if($mutex){$mutex.Dispose()}}
