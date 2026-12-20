# Portable service path. No Windows feature or real WSL registration is changed.
$ErrorActionPreference='Stop'
$root=Split-Path $PSScriptRoot -Parent
$base=Join-Path ([IO.Path]::GetTempPath()) ([guid]::NewGuid().ToString('N'))
$cfgPath=Join-Path $base 'service.json'
$null=[IO.Directory]::CreateDirectory($base)
try{
    $env:USERPROFILE=$base
    @{Base=$base;InstallDirectory=$base;StateDirectory=$base;CacheDirectory=(Join-Path $base 'Modelle');Sources=@();Models=@();TokenFile='';ModulePorts=@(8443);WslRamGiB=8;Commander=$false;VerifyModelFiles=$true;CleanupModelStaging=$false;KeepDownloads=$false}|ConvertTo-Json|Set-Content $cfgPath
    . (Join-Path $root 'windows/Engine.ps1') -ConfigPath $cfgPath -Action Service
    function Registered-Distros { 'kienzledoku-server' }
    function Invoke-WslManagement([string[]]$Arguments,[switch]$Capture){
        if($Arguments[0] -eq '--list'){return 'kienzledoku-server'}
        if($Arguments[0] -ne '--terminate' -or $Arguments[1] -ne 'kienzledoku-server'){throw 'Unzulässige WSL-Aktion'}
    }
    function Wsl([string[]]$Arguments,[switch]$Capture){
        if($Arguments[0] -eq 'uname'){return 'microsoft-standard-WSL2'}
        if($Arguments[0] -eq 'cat'){return 'systemd'}
        if($Arguments[0] -eq 'wslpath'){return '/mnt/c/test'}
        if($Arguments[0] -eq 'python3'){
            if($script:bad){return 'bad'}
            return $Arguments[-1]
        }
    }
    function Progress {}
    Ensure-Wsl
    $limits=Get-Content (Join-Path $base '.wslconfig') -Raw
    if($limits -notmatch 'memory=8GB' -or $limits -notmatch 'networkingMode=mirrored' -or $limits -notmatch 'hostAddressLoopback=true'){throw $limits}
    $dst=Join-Path $base 'weight.bin'
    function Get-RequiredFiles { [pscustomobject]@{bytes=3;url='local';path='weight.bin'} }
    function Get-ModelSourceGroups {[pscustomobject]@{Local=@();Remote=@()}}
    function Find-ModelFile {return $null}
    function Get-Download { [IO.File]::WriteAllText($dst,'abc') }
    function Test-ModelFile {return $true}
    foreach($case in @('move','keep','failure')){
        $script:bad=($case -eq 'failure')
        $script:Cfg.KeepDownloads=($case -eq 'keep')
        $script:ModelPlan=@{'weight.bin'=[pscustomobject]@{Kind='pending';Target=$dst;Source='';Owned=$false}}
        try{Ensure-InstallModels;if($script:bad){throw 'Fehlende Empfangsbestätigung wurde ignoriert.'}}
        catch{if(!$script:bad -or $_.Exception.Message -notmatch 'SHA-256'){throw}}
        if((Test-Path $dst) -ne ($case -ne 'move')){throw "Ungültiger Downloadzustand $case"}
        if(Test-Path $dst){Remove-Item $dst}
    }
    Write-Output 'PASS Dienstkonfiguration, separates WSL-Limit, Übernahme, Archiv und fehlender SHA-256-Nachweis'
}finally{Remove-Item -LiteralPath $base -Recurse -Force}

