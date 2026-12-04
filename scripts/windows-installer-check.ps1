# Runs a check build of the Windows installer on a Windows desktop and
# prints what it finds (plan 0022, Phase 4; docs/design/testing.md,
# Windows). The check build is FROSTMAIL_INSTALLER_CHECK=1
# scripts/windows-installer.sh's: it installs as "Frostmail Check", beside
# a real install, which this script never touches. Everything it makes is
# under 3 places of the user's, all the check's own:
#   %LOCALAPPDATA%\Programs\Frostmail Check   the install
#   %LOCALAPPDATA%\Frostmail Check            the check's mail (Data, Cache)
#   -Work                                     the client's settings and logs
# and its maild listens on a pipe of its own.
#
# Usage: windows-installer-check.ps1 -Step STEP [-Setup FILE] [-Fixture DIR]
#          [-Work DIR] [-Out FILE] [-Shot FILE]
# Steps:
#   install       a silent install, then state
#   state         the entry, the files, the registrations, the versions
#   start         the installed client on the check's pipe: its window, and
#                 mailctl account list; -Shot takes a picture of the screen
#   stop          stops what runs from the install's folder
#   uninstall     a silent uninstall, then state
#   refuse        a silent install into the check's mail folder: it must
#                 be refused, with the folder as it was
#   no-webview2   a silent install told that there is no WebView2 runtime
#   stage-tauri, stage-mygo, stage-nsgo
#                 what an earlier installer left, made by hand from files
#                 of no content, for an install over it
#   clean         removes everything the check made (-Work aside)
# -Fixture is a maild data folder of made-up mail, copied to the check's
# Data when that folder is not there yet.
param(
    [Parameter(Mandatory)][string]$Step,
    [string]$Setup = '',
    [string]$Fixture = '',
    [string]$Work = (Join-Path $env:TEMP 'frostmail-installer-check'),
    [string]$Out = '',
    [string]$Shot = ''
)
$ErrorActionPreference = 'Stop'

$local = [Environment]::GetFolderPath('LocalApplicationData')
$inst = Join-Path $local 'Programs\Frostmail Check'
$root = Join-Path $local 'Frostmail Check'
$data = Join-Path $root 'Data'
$exe = Join-Path $inst 'Frostmail Check.exe'
$pipe = '\\.\pipe\frostmail-installer-check'
$entry = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail.Check'
$appId = 'HKCU:\Software\Classes\AppUserModelId\org.frostyard.Frostmail.Check'
$scheme = 'HKCU:\Software\Classes\frostmail-toast-check'
$tauri = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\Frostmail Check'
$vendor = 'HKCU:\Software\frostyard-check'
$nsgo = 'HKCU:\Software\Classes\CLSID\{cbc19a5f-636e-5e59-b271-604512d62628}'
$wails = 'HKCU:\Software\Classes\AppUserModelId\Frostmail-test'
$menu = Join-Path ([Environment]::GetFolderPath('Programs')) 'Frostmail Check.lnk'
$real = 'HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\org.frostyard.Frostmail'

$lines = New-Object System.Collections.Generic.List[string]
function Say([string]$line) {
    $lines.Add($line)
    Write-Output $line
}
function Finish([int]$code) {
    Say "done exit=$code"
    if ($Out) { $lines | Set-Content -Encoding UTF8 $Out }
    exit $code
}

# The check's processes take everything from here: a pipe and folders of
# the check's own, no sync, no keyring, and a client that is a test's
# instance to Windows.
function CheckEnvironment {
    New-Item -ItemType Directory -Force -Path "$Work\appdata", "$Work\localappdata", "$Work\temp" | Out-Null
    $env:FROSTMAIL_SOCKET = $pipe
    $env:FROSTMAIL_DATA_DIR = $data
    $env:FROSTMAIL_CACHE_DIR = Join-Path $root 'Cache'
    $env:FROSTMAIL_SYNC = 'off'
    $env:FROSTMAIL_SECRETS = 'file'
    $env:FROSTMAIL_INSTANCE = 'installer-check'
    $env:FROSTMAIL_NOTIFIER = Join-Path $Work 'no-notifier.exe'
    $env:FROSTMAIL_APP = $exe
    $env:FROSTMAIL_OPEN_LOG = Join-Path $Work 'open.log'
    $env:APPDATA = "$Work\appdata"
    $env:LOCALAPPDATA = "$Work\localappdata"
    $env:TEMP = "$Work\temp"
    $env:TMP = "$Work\temp"
}

function NeedSetup {
    if (-not $Setup -or -not (Test-Path $Setup)) { Say "no installer at '$Setup'"; Finish 2 }
    if ((Split-Path $Setup -Leaf) -notlike 'frostmail-check-*') {
        Say "'$Setup' is not a check build (frostmail-check-...): this script runs no other installer"
        Finish 2
    }
    Say "installer: $(Split-Path $Setup -Leaf), SHA-256 $((Get-FileHash $Setup -Algorithm SHA256).Hash.ToLower())"
}

function FixtureData {
    if ($Fixture -and -not (Test-Path $data)) {
        New-Item -ItemType Directory -Force -Path $root | Out-Null
        Copy-Item -Recurse $Fixture $data
        Say "copied the fixture's data to $data"
    }
}

# Runs a program and waits for that process alone: the installer starts
# maild, which outlives it.
function Run([string]$file, [string]$arguments) {
    $p = Start-Process -FilePath $file -ArgumentList $arguments -PassThru
    $p.WaitForExit()
    return $p.ExitCode
}

function FirstLine([string]$file, [string]$argument) {
    if (-not (Test-Path $file)) { return '(no file)' }
    $o = Join-Path $Work 'version.out'
    try {
        Start-Process -FilePath $file -ArgumentList $argument -Wait -WindowStyle Hidden -RedirectStandardOutput $o -RedirectStandardError (Join-Path $Work 'version.err')
    } catch {
        # A staged file is no program.
        return '(not a program)'
    }
    $l = Get-Content $o -TotalCount 1
    if ($l) { return $l } else { return '(no output)' }
}

function Count([string]$folder) {
    if (-not (Test-Path $folder)) { return '(no folder)' }
    return @(Get-ChildItem -Recurse -File -Force $folder).Count
}

function Names([string]$folder) {
    if (-not (Test-Path $folder)) { return @('(no folder)') }
    return @(Get-ChildItem -Recurse -Force $folder | ForEach-Object { $_.FullName.Substring($folder.Length) } | Sort-Object)
}

function Value([string]$key, [string]$name) {
    $k = Get-Item -LiteralPath $key -ErrorAction SilentlyContinue
    if (-not $k) { return '(no key)' }
    $v = $k.GetValue($name)
    if ($null -eq $v) { return '(no value)' } else { return "$v" }
}

function Running([string]$folder) {
    $prefix = $folder.TrimEnd('\') + '\'
    return @(Get-CimInstance Win32_Process | Where-Object { $_.ExecutablePath -and $_.ExecutablePath.StartsWith($prefix, [StringComparison]::OrdinalIgnoreCase) })
}

function State {
    Say "entry DisplayVersion: $(Value $entry 'DisplayVersion')"
    Say "entry DisplayName: $(Value $entry 'DisplayName')"
    Say "entry InstallLocation: $(Value $entry 'InstallLocation')"
    Say "entry EstimatedSize (KB): $(Value $entry 'EstimatedSize')"
    if (Test-Path $inst) {
        foreach ($f in Get-ChildItem -Force $inst | Sort-Object Name) { Say "file: $($f.Name) $($f.Length)" }
    } else {
        Say 'file: (no install folder)'
    }
    Say "registration, the notifier's id: DisplayName $(Value $appId 'DisplayName'), IconUri $(Value $appId 'IconUri')"
    Say "registration, the toast scheme: $(Value "$scheme\shell\open\command" '')"
    Say "Start menu shortcut: $(Test-Path $menu)"
    Say "maild: $(FirstLine (Join-Path $inst 'maild.exe') '-version')"
    Say "mailctl: $(FirstLine (Join-Path $inst 'mailctl.exe') '--version')"
    Say "the check's Data: $(Count $data) files"
    if (Test-Path $root) {
        Say "the check's mail folder holds: $((Get-ChildItem -Force $root | Sort-Object Name | ForEach-Object { $_.Name }) -join ', ')"
    }
    Say "the Tauri entry: $(Value $tauri 'InstallLocation'); the vendor key: $(Test-Path "$vendor\Frostmail")"
    Say "NSGo's activator: $(Value "$nsgo\LocalServer32" '')"
    $activator = Value $wails 'CustomActivator'
    Say "the app's own notification name (Frostmail-test): activator $activator"
    if ($activator -like '{*') {
        Say "  its program: $(Value "HKCU:\Software\Classes\CLSID\$activator\LocalServer32" '')"
    }
    foreach ($p in Running $inst) { Say "running: $($p.Name) $($p.ProcessId)" }
    # The real install is not the check's: these lines show it as it is.
    Say "the real install's entry: $(Value $real 'DisplayName') $(Value $real 'DisplayVersion') in $(Value $real 'InstallLocation')"
    Say "the real install's mail folder is there: $(Test-Path (Join-Path $local 'Frostmail\Data'))"
}

function Stage([string]$folder, [string[]]$files) {
    New-Item -ItemType Directory -Force -Path $folder | Out-Null
    foreach ($f in $files) { Set-Content -Path (Join-Path $folder $f) -Value "staged by windows-installer-check.ps1: $f" }
}

New-Item -ItemType Directory -Force -Path $Work | Out-Null
$sidecars = 'maild.exe', 'mailctl.exe', 'frostmail-notify.exe', 'frostmail.png'

switch ($Step) {
    'install' {
        NeedSetup
        FixtureData
        CheckEnvironment
        $code = Run $Setup '/S'
        Say "install: exit $code"
        Start-Sleep 3
        State
        Finish $code
    }
    'state' {
        State
        Finish 0
    }
    'start' {
        if (-not (Test-Path $exe)) { Say "no client at $exe"; Finish 2 }
        CheckEnvironment
        if (-not (Running $inst | Where-Object { $_.Name -eq 'maild.exe' })) {
            Start-Process -FilePath (Join-Path $inst 'maild.exe') -WindowStyle Hidden
            Start-Sleep 5
        }
        $accounts = & (Join-Path $inst 'mailctl.exe') account list 2>&1
        foreach ($a in $accounts) { Say "mailctl account list: $a" }
        $p = Start-Process -FilePath $exe -PassThru
        $title = ''
        for ($i = 0; $i -lt 60 -and -not $title; $i++) {
            Start-Sleep -Milliseconds 500
            $p.Refresh()
            if ($p.HasExited) { break }
            if ($p.MainWindowHandle -ne 0) { $title = $p.MainWindowTitle }
        }
        Say "client: process $($p.Id), exited $($p.HasExited), window title '$title'"
        if ($Shot) {
            Start-Sleep 6
            Add-Type -AssemblyName System.Windows.Forms, System.Drawing
            $b = [System.Windows.Forms.Screen]::PrimaryScreen.Bounds
            $bmp = New-Object System.Drawing.Bitmap $b.Width, $b.Height
            $g = [System.Drawing.Graphics]::FromImage($bmp)
            $g.CopyFromScreen($b.Location, [System.Drawing.Point]::Empty, $b.Size)
            $bmp.Save($Shot, [System.Drawing.Imaging.ImageFormat]::Png)
            Say "picture: $Shot ($($b.Width)x$($b.Height))"
        }
        if ($title) { Finish 0 } else { Finish 1 }
    }
    'stop' {
        foreach ($p in Running $inst) {
            Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue
            Say "stopped: $($p.Name) $($p.ProcessId)"
        }
        Finish 0
    }
    'uninstall' {
        $un = Join-Path $inst 'Uninstall.exe'
        if (-not (Test-Path $un)) { Say "no uninstaller at $un"; Finish 2 }
        Say "before: the check's Data: $(Count $data) files"
        $code = Run $un '/S'
        Say "uninstall: exit $code"
        # The uninstaller goes on in a copy of itself: wait for its folder.
        for ($i = 0; $i -lt 60 -and (Test-Path $inst); $i++) { Start-Sleep -Milliseconds 500 }
        State
        Finish $code
    }
    'refuse' {
        NeedSetup
        FixtureData
        CheckEnvironment
        $before = Names $root
        Say "before: $($before.Count) names under $root; the install folder is there: $(Test-Path $inst)"
        # /D= is the last argument, with no quotes.
        $code = Run $Setup "/S /D=$root"
        Start-Sleep 2
        $after = Names $root
        $same = -not (Compare-Object $before $after)
        Say "refuse: exit $code; $($after.Count) names after; the list is the same: $same"
        if ($code -ne 0 -and $same) { Finish 0 } else { Finish 1 }
    }
    'no-webview2' {
        NeedSetup
        CheckEnvironment
        $env:FROSTMAIL_CHECK_NO_WEBVIEW2 = '1'
        $was = Test-Path $inst
        $code = Run $Setup '/S'
        Start-Sleep 2
        Say "no-webview2: exit $code; the install folder was there: $was, is there: $(Test-Path $inst); entry: $(Value $entry 'DisplayVersion')"
        if ($code -ne 0) { Finish 0 } else { Finish 1 }
    }
    'stage-tauri' {
        # The Tauri app was installed in the folder that holds the mail.
        FixtureData
        Stage $root (@('frostmail.exe', 'uninstall.exe') + $sidecars)
        New-Item -Force -Path $tauri | Out-Null
        Set-ItemProperty -Path $tauri -Name InstallLocation -Value "`"$root`""
        New-Item -Force -Path "$vendor\Frostmail" | Out-Null
        Say "staged a Tauri install in $root"
        State
        Finish 0
    }
    'stage-mygo' {
        Stage $inst (@('Frostmail Check.exe', 'frostmail-nsgo.exe', '.mygo-files', 'Uninstall.exe') + $sidecars)
        New-Item -Force -Path $entry | Out-Null
        Set-ItemProperty -Path $entry -Name InstallLocation -Value $inst
        Set-ItemProperty -Path $entry -Name DisplayVersion -Value '0.10.0'
        Say "staged a MyGo install in $inst"
        State
        Finish 0
    }
    'stage-nsgo' {
        Stage $inst (@('Frostmail Check.exe', 'THIRD_PARTY_NOTICES.txt', '.mygo-files', 'Uninstall.exe') + $sidecars)
        New-Item -Force -Path $entry | Out-Null
        Set-ItemProperty -Path $entry -Name InstallLocation -Value $inst
        Set-ItemProperty -Path $entry -Name DisplayVersion -Value '0.9.0'
        New-Item -Force -Path "$nsgo\LocalServer32" | Out-Null
        Set-Item -Path "$nsgo\LocalServer32" -Value "`"$exe`" --nsgo-toast-activation"
        Say "staged an NSGo install in $inst"
        State
        Finish 0
    }
    'clean' {
        foreach ($p in (Running $inst) + (Running $root)) { Stop-Process -Id $p.ProcessId -Force -ErrorAction SilentlyContinue }
        Start-Sleep 1
        foreach ($d in $inst, $root) {
            if (Test-Path $d) { Remove-Item -Recurse -Force $d }
        }
        foreach ($k in $entry, $appId, $scheme, $tauri, $vendor, $nsgo) {
            if (Test-Path $k) { Remove-Item -Recurse -Force $k }
        }
        if (Test-Path $menu) { Remove-Item -Force $menu }
        # The name a test's instance gives Windows is the live tests' too:
        # it goes only while it names the check's program.
        $activator = Value $wails 'CustomActivator'
        if ($activator -like '{*') {
            $class = "HKCU:\Software\Classes\CLSID\$activator"
            if ((Value "$class\LocalServer32" '').StartsWith("`"$exe`"", [StringComparison]::OrdinalIgnoreCase)) {
                foreach ($k in $class, $wails, 'HKCU:\Software\Frostmail-test') {
                    if (Test-Path $k) { Remove-Item -Recurse -Force $k }
                }
            }
        }
        State
        Finish 0
    }
    default {
        Say "unknown step '$Step'"
        Finish 2
    }
}
