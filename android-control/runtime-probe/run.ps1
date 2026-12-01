# Drives one probe run on the target phone without manual tapping:
#   - starts `adb install` in the background and answers the ColorOS install
#     interception ("继续安装") when it appears;
#   - launches the probe, brings up 19884 and polls the result page until
#     probe.done;
#   - taps the Shizuku permission dialog ("始终允许" for -Permission allow,
#     "拒绝" for -Permission deny) once it appears;
#   - writes the run JSON plus host-side checks under
#     android-control/build-probe/runs/ (gitignored).
#
# The UI lookups use `uiautomator dump` text/bounds; a missing expected button is
# reported as a finding, never guessed by coordinates.
param(
    [ValidateSet('deny', 'allow')]
    [string]$Permission = 'allow',
    [switch]$NoInstall,
    [switch]$Uninstall,
    [int]$ResultPort = 19884,
    [int]$TimeoutSeconds = 240
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repository = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..'))
$apk = Join-Path $repository 'android-control/build-probe/probe.apk'
$runsDirectory = Join-Path $repository 'android-control/build-probe/runs'
$package = 'com.mobileuse.vnext.probe'
New-Item -ItemType Directory -Path $runsDirectory -Force | Out-Null

$adb = (Get-Command adb -ErrorAction SilentlyContinue)
if ($null -eq $adb) {
    throw 'adb is not on PATH.'
}
$adbPath = $adb.Source

function Invoke-Adb {
    param([string[]]$AdbArguments)
    $output = & $adbPath @AdbArguments 2>&1
    return @{ Code = $LASTEXITCODE; Text = ($output -join "`n") }
}

function Get-UiNodes {
    Invoke-Adb @('shell', 'uiautomator', 'dump', '/sdcard/probe-ui.xml') | Out-Null
    $xml = (Invoke-Adb @('exec-out', 'cat', '/sdcard/probe-ui.xml')).Text
    Invoke-Adb @('shell', 'rm', '/sdcard/probe-ui.xml') | Out-Null
    $nodes = @()
    foreach ($match in [regex]::Matches($xml, '<node[^>]*>')) {
        $textMatch = [regex]::Match($match.Value, 'text="([^"]*)"')
        $boundsMatch = [regex]::Match($match.Value, 'bounds="\[(\d+),(\d+)\]\[(\d+),(\d+)\]"')
        if (-not $boundsMatch.Success) {
            continue
        }
        $text = if ($textMatch.Success) { $textMatch.Groups[1].Value } else { '' }
        $centerX = [int]((
            [int]$boundsMatch.Groups[1].Value + [int]$boundsMatch.Groups[3].Value) / 2)
        $centerY = [int]((
            [int]$boundsMatch.Groups[2].Value + [int]$boundsMatch.Groups[4].Value) / 2)
        $nodes += [pscustomobject]@{ Text = $text; X = $centerX; Y = $centerY }
    }
    return $nodes
}

function Tap-Text {
    param([string]$Label)
    $nodes = Get-UiNodes
    $node = $nodes | Where-Object { $_.Text -eq $Label } | Select-Object -First 1
    if ($null -eq $node) {
        return $false
    }
    Invoke-Adb @('shell', 'input', 'tap', [string]$node.X, [string]$node.Y) | Out-Null
    Write-Output ("tapped '{0}' at {1},{2}" -f $Label, $node.X, $node.Y)
    return $true
}

function Install-Probe {
    if ($NoInstall) {
        return
    }
    $log = Join-Path $runsDirectory 'install.log'
    $err = Join-Path $runsDirectory 'install.err.log'
    $process = Start-Process -FilePath $adbPath -ArgumentList @('install', '-r', $apk) `
        -PassThru -RedirectStandardOutput $log -RedirectStandardError $err -WindowStyle Hidden
    $deadline = (Get-Date).AddSeconds(180)
    while (-not $process.HasExited -and (Get-Date) -lt $deadline) {
        if (Tap-Text '继续安装') {
            Start-Sleep -Milliseconds 1500
            continue
        }
        if (Tap-Text '安装') {
            Start-Sleep -Milliseconds 1500
            continue
        }
        Start-Sleep -Milliseconds 800
    }
    if (-not $process.HasExited) {
        $process.Kill()
        throw 'adb install did not finish within 180s.'
    }
    $result = Get-Content -LiteralPath $log -Raw -ErrorAction SilentlyContinue
    if ($process.ExitCode -ne 0 -or $result -notmatch 'Success') {
        throw "adb install failed: $result $(Get-Content -LiteralPath $err -Raw -ErrorAction SilentlyContinue)"
    }
    Invoke-Adb @('shell', 'input', 'keyevent', 'KEYCODE_HOME') | Out-Null
    $deadline = (Get-Date).AddSeconds(60)
    while ((Get-Date) -lt $deadline) {
        $path = (Invoke-Adb @('shell', 'pm', 'path', $package)).Text
        if ($path -match 'package:') {
            return
        }
        Start-Sleep -Milliseconds 500
    }
    throw "Package $package did not appear after install."
}

function Get-ProbeResult {
    try {
        $response = Invoke-WebRequest -Uri "http://127.0.0.1:$ResultPort/probe-result" `
            -UseBasicParsing -TimeoutSec 5
        return $response.Content
    } catch {
        return $null
    }
}

Install-Probe
Invoke-Adb @('forward', "tcp:$ResultPort", "tcp:$ResultPort") | Out-Null
Invoke-Adb @('shell', 'am', 'force-stop', $package) | Out-Null
Invoke-Adb @('shell', 'monkey', '-p', $package, '-c', 'android.intent.category.LAUNCHER', '1') | Out-Null

$button = if ($Permission -eq 'allow') { '始终允许' } else { '拒绝' }
$tapped = $false
$deadline = (Get-Date).AddSeconds($TimeoutSeconds)
$resultJson = $null
while ((Get-Date) -lt $deadline) {
    $content = Get-ProbeResult
    if ($null -ne $content) {
        $parsed = $content | ConvertFrom-Json
        if ($parsed.probe.done -eq $true) {
            $resultJson = $content
            break
        }
    }
    if (-not $tapped) {
        if (Tap-Text $button) {
            $tapped = $true
            Start-Sleep -Milliseconds 1500
            continue
        }
    }
    Start-Sleep -Milliseconds 1000
}
if ($null -eq $resultJson) {
    throw "Probe did not finish within $TimeoutSeconds s (permission=$Permission)."
}

$parsed = $resultJson | ConvertFrom-Json
$runNumber = $parsed.probe.run
$runFile = Join-Path $runsDirectory ("run-{0}-{1}.json" -f $runNumber, $Permission)
$resultJson | Set-Content -Encoding UTF8 -LiteralPath $runFile

$hostChecks = @()
$hostChecks += '# host checks ' + (Get-Date).ToString('s')
$hostChecks += '## ps'
$hostChecks += (Invoke-Adb @('shell', 'ps -A -o USER,PID,ARGS | grep -i mobileuse')).Text
$hostChecks += '## listening loopback ports'
$hostChecks += (Invoke-Adb @('shell', 'cat /proc/net/tcp /proc/net/tcp6 2>/dev/null | grep -E ":(4DA8|4DAA|4DAC) "')).Text
$hostChecks += '## nativeLibraryDir'
$nativeDir = $parsed.paths.native_library_dir
$hostChecks += (Invoke-Adb @('shell', "ls -lZ $nativeDir/")).Text
$checksFile = Join-Path $runsDirectory ("run-{0}-{1}-host.txt" -f $runNumber, $Permission)
$hostChecks -join "`n" | Set-Content -Encoding UTF8 -LiteralPath $checksFile

Write-Output ("run={0} permission={1} done={2} permission_state={3} requested={4}" -f
    $runNumber, $Permission, $parsed.probe.done, $parsed.shizuku.permission_state,
    $parsed.shizuku.permission_requested)
Write-Output ("service health={0} contract={1} can_start={2} lock_second={3}" -f
    $parsed.service.health_status, $parsed.service.contract_version,
    $parsed.service.can_start, $parsed.lock.second_exit)
Write-Output ("mcp unauth={0} init={1} protocol={2} server={3}" -f
    $parsed.mcp.unauth_status, $parsed.mcp.init_status,
    $parsed.mcp.init_protocol_version, $parsed.mcp.init_server_name)
Write-Output ("unix mode={0} client_peer={1} server_peer={2} echo={3}" -f
    $parsed.unix.mode, $parsed.unix.client_peer_uid, $parsed.unix.server_peer_uid,
    $parsed.unix.token_echo)
if ($null -ne $parsed.PSObject.Properties['streams']) {
    Write-Output ("streams full={0}/{1}/{2} early={3}/{4} over={5}/{6} shot={7}/{8}/{9}x{10}" -f
        $parsed.streams.sample_full.status, $parsed.streams.sample_full.received,
        $parsed.streams.sample_full.digest_match,
        $parsed.streams.sample_early_close.status, $parsed.streams.sample_early_close.received,
        $parsed.streams.sample_over_limit.status, $parsed.streams.sample_over_limit.received,
        $parsed.streams.screenshot.status, $parsed.streams.screenshot.bytes,
        $parsed.streams.screenshot.width, $parsed.streams.screenshot.height)
} else {
    Write-Output 'streams: not run (Shizuku user service not bound)'
}
if ($null -ne $parsed.PSObject.Properties['shizuku'] -and
        $null -ne $parsed.shizuku.PSObject.Properties['user_service']) {
    Write-Output ("shizuku user_service uid={0} pid={1} setype={2} exits={3}/{4} unbind={5} rebind={6}" -f
        $parsed.shizuku.user_service.uid, $parsed.shizuku.user_service.pid,
        $parsed.shizuku.user_service.setype, $parsed.shizuku.exit_codes.zero,
        $parsed.shizuku.exit_codes.seven, $parsed.shizuku.unbind.disconnected,
        $parsed.shizuku.unbind.rebind)
}
Write-Output ("stops service={0}/{1}/{2} mcp={3}/{4}/{5}" -f
    $parsed.stops.service.signal, $parsed.stops.service.exit, $parsed.stops.service.port_closed,
    $parsed.stops.mcp.signal, $parsed.stops.mcp.exit, $parsed.stops.mcp.port_closed)
Write-Output ("result saved: {0}" -f $runFile)

if ($Uninstall) {
    Invoke-Adb @('shell', 'am', 'force-stop', $package) | Out-Null
    $uninstallResult = Invoke-Adb @('uninstall', $package)
    Write-Output ("uninstall: {0}" -f $uninstallResult.Text)
    Invoke-Adb @('forward', '--remove', "tcp:$ResultPort") | Out-Null
    $remaining = (Invoke-Adb @('shell', 'pm', 'path', $package)).Text
    if ($remaining -match 'package:') {
        throw "Package still installed after uninstall: $remaining"
    }
}