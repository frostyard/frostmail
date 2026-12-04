# Run the Wails client's live tests (cmd/frostmail-wails) in a real WebView2
# window: the page under the app's policy, the hostile corpus in the
# reader's frame, the web view's policy, and the web view Wails makes after
# a failure. scripts/wails-live.sh is the same on Linux.
#
# Run it from the repository root, in a session with a desktop: a window
# opens. The UI must be built first (make wails-ui), since the test program
# embeds it.
#
#   scripts\wails-live.ps1                 build the test program, and run it
#   scripts\wails-live.ps1 -Exe FILE       run a program built elsewhere
#                                          (GOOS=windows CGO_ENABLED=0
#                                          go test -c -tags
#                                          integration,production)
#   scripts\wails-live.ps1 -Run PATTERN    only the tests that match
#   scripts\wails-live.ps1 -Skip NAME      leave a part of the policy off, to
#                                          see its test fail: navigation,
#                                          newwindow, request, later, field;
#                                          or one of Windows' menus:
#                                          textmenu, sysmenu
#   scripts\wails-live.ps1 -Tags integration
#                                          build without Wails' production
#                                          tag, to see TestNoDeveloperTools
#                                          fail
#
# The tests run the build a person runs: with Wails' production tag (plan
# 0022, Phase 3, row 16).
#
# The run keeps to folders of its own under build\wails-live: the app's
# files, WebView2's data and the temporary files. Its pipe has the run's
# own name. It writes 1 thing outside those folders: Wails' notification
# service registers the test program in the user's registry, under the
# name Frostmail-test, which is not the app's (desktop_windows.go). It writes out.log and err.log there, prints them, and exits with
# the tests' code.
param(
    [string]$Exe = '',
    [string]$Run = '',
    [string]$Skip = '',
    [string]$Tags = 'integration,production'
)
$ErrorActionPreference = 'Stop'

$root = (Get-Location).Path
$shell = Join-Path $root 'cmd\frostmail-wails'
if (-not (Test-Path (Join-Path $root 'internal\render\testdata\hostile'))) {
    throw 'wails-live: run from the repository root'
}
$work = Join-Path $root 'build\wails-live'
New-Item -ItemType Directory -Force $work | Out-Null

if ($Exe) {
    $program = (Resolve-Path $Exe).Path
} else {
    if (-not (Test-Path (Join-Path $shell 'frontend\dist\index.html'))) {
        throw 'wails-live: no built UI; run make wails-ui first'
    }
    # Built with the user's own folders, where Go keeps its cache.
    $program = Join-Path $work 'frostmail-live.test.exe'
    $env:CGO_ENABLED = '0'
    Push-Location $shell
    try {
        go test -c -tags $Tags -o $program .
        if ($LASTEXITCODE -ne 0) { throw "wails-live: the build exited with $LASTEXITCODE" }
    } finally {
        Pop-Location
    }
}

$env:APPDATA = Join-Path $work 'appdata'
$env:LOCALAPPDATA = Join-Path $work 'localappdata'
$env:TEMP = Join-Path $work 'temp'
$env:TMP = $env:TEMP
New-Item -ItemType Directory -Force $env:APPDATA, $env:LOCALAPPDATA, $env:TEMP | Out-Null
$env:FROSTMAIL_LIVE_SKIP = $Skip

$out = Join-Path $work 'out.log'
$err = Join-Path $work 'err.log'
Remove-Item $out, $err -ErrorAction SilentlyContinue
$arguments = @('-test.v', '-test.count=1', '-test.timeout=5m')
if ($Run) { $arguments += "-test.run=$Run" }
# The tests read the hostile corpus by a path from the shell's folder.
$test = Start-Process -FilePath $program -ArgumentList $arguments -WorkingDirectory $shell `
    -NoNewWindow -Wait -PassThru -RedirectStandardOutput $out -RedirectStandardError $err
Get-Content $out
Get-Content $err
"wails-live: the tests exited with $($test.ExitCode)"
exit $test.ExitCode
