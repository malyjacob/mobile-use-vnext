<#
.SYNOPSIS
Prepares and verifies local benchmark caches and (with -CheckOnly) checks target Android device readiness.

.PARAMETER CheckOnly
Verify local cache, ADB device, pinned 5 apps, privacy/permission guards, on-device assets, probe.apk permissions, and http://127.0.0.1:18881/health without modifying device apps.

.PARAMETER Device
Optional ADB device serial. Defaults to the single online device from `adb devices`.

.PARAMETER CacheDir
Local cache directory for APKs, assets, and mcp_token.txt. Defaults to `.state/eval-probe`.

.PARAMETER HealthUrl
Local forwarded health endpoint URL. Defaults to `http://127.0.0.1:18881/health`.

.PARAMETER PushAssets
Push verified ZIM and MP4 assets to `/sdcard/Download/MobileUseBench/` on the target device (never installs or uninstalls APKs).
#>
param(
    [switch]$CheckOnly,
    [string]$Device = "",
    [string]$CacheDir = ".state/eval-probe",
    [string]$HealthUrl = "http://127.0.0.1:18881/health",
    [switch]$PushAssets
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$ScriptDir = Split-Path -Parent $MyInvocation.MyCommand.Path
$EvalDir = Split-Path -Parent $ScriptDir
$RepoRoot = Split-Path -Parent $EvalDir
$ManifestPath = Join-Path $EvalDir "apps-manifest.json"

if (-not [System.IO.Path]::IsPathRooted($CacheDir)) {
    $CacheDir = [System.IO.Path]::GetFullPath((Join-Path $RepoRoot $CacheDir))
}

$ApksDir = Join-Path $CacheDir "apks"
$AssetsDir = Join-Path $CacheDir "assets"

if (-not (Test-Path -LiteralPath $ManifestPath -PathType Leaf)) {
    throw "Manifest not found: $ManifestPath"
}

$Manifest = Get-Content -LiteralPath $ManifestPath -Raw -Encoding UTF8 | ConvertFrom-Json

function Get-FileSha256Lower {
    param([string]$Path)
    return (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
}

function Ensure-Directory {
    param([string]$Path)
    if (-not (Test-Path -LiteralPath $Path -PathType Container)) {
        New-Item -ItemType Directory -Path $Path -Force | Out-Null
    }
}

function Download-VerifiedFile {
    param(
        [string]$Url,
        [string]$DestinationPath,
        [string]$ExpectedSha256,
        [long]$ExpectedSize
    )
    $ExpectedSha256 = $ExpectedSha256.ToLowerInvariant()
    if (Test-Path -LiteralPath $DestinationPath -PathType Leaf) {
        $actualLen = (Get-Item -LiteralPath $DestinationPath).Length
        $actualSha = Get-FileSha256Lower -Path $DestinationPath
        if ($actualLen -eq $ExpectedSize -and $actualSha -eq $ExpectedSha256) {
            Write-Host "[OK] Cached: $DestinationPath (size=$actualLen, sha256=$($actualSha.Substring(0, 12))...)"
            return
        }
        if ($CheckOnly) {
            throw "Cached file mismatch at ${DestinationPath}: size=$actualLen (expected $ExpectedSize), sha256=$actualSha (expected $ExpectedSha256)"
        }
        Write-Warning "Cached file hash/size mismatch for $DestinationPath; re-downloading."
    } elseif ($CheckOnly) {
        throw "Missing cached file in -CheckOnly mode: $DestinationPath"
    }

    Ensure-Directory -Path (Split-Path -Parent $DestinationPath)
    $partPath = "$DestinationPath.part"
    if (Test-Path -LiteralPath $partPath) {
        Remove-Item -LiteralPath $partPath -Force
    }

    Add-Type -AssemblyName System.Net.Http
    $handler = [System.Net.Http.HttpClientHandler]::new()
    $handler.AllowAutoRedirect = $true
    $client = [System.Net.Http.HttpClient]::new($handler)
    $client.Timeout = [TimeSpan]::FromMinutes(10)
    $client.DefaultRequestHeaders.UserAgent.ParseAdd("mobile-use-eval-setup/1.0")
    try {
        Write-Host "[DL] Downloading $Url -> $DestinationPath"
        $response = $client.GetAsync($Url, [System.Net.Http.HttpCompletionOption]::ResponseHeadersRead).GetAwaiter().GetResult()
        if (-not $response.IsSuccessStatusCode) {
            throw "Download failed for $Url with HTTP $([int]$response.StatusCode) $($response.ReasonPhrase)"
        }
        $inStream = $response.Content.ReadAsStreamAsync().GetAwaiter().GetResult()
        try {
            $outStream = [System.IO.File]::Open($partPath, [System.IO.FileMode]::Create, [System.IO.FileAccess]::Write, [System.IO.FileShare]::None)
            try {
                $inStream.CopyTo($outStream)
            } finally {
                $outStream.Dispose()
            }
        } finally {
            $inStream.Dispose()
        }

        $partLen = (Get-Item -LiteralPath $partPath).Length
        $partSha = Get-FileSha256Lower -Path $partPath
        if ($ExpectedSize -gt 0 -and $partLen -ne $ExpectedSize) {
            throw "Size mismatch for ${Url}: got $partLen, expected $ExpectedSize"
        }
        if ($partSha -ne $ExpectedSha256) {
            throw "SHA-256 mismatch for ${Url}: got $partSha, expected $ExpectedSha256"
        }
        [System.IO.File]::Move($partPath, $DestinationPath, $true)
        Write-Host "[OK] Verified & stored: $DestinationPath"
    } catch {
        if (Test-Path -LiteralPath $partPath) {
            Remove-Item -LiteralPath $partPath -Force -ErrorAction SilentlyContinue
        }
        throw
    } finally {
        $client.Dispose()
        $handler.Dispose()
    }
}

function Test-VideoFixture {
    param(
        [string]$VideoPath,
        [double]$ExpectedDuration,
        [int]$ExpectedWidth,
        [int]$ExpectedHeight,
        [int]$ExpectedFps
    )
    $ffprobeCmd = Get-Command ffprobe -ErrorAction SilentlyContinue
    if (-not $ffprobeCmd) {
        throw "ffprobe not found on PATH"
    }
    $probeJson = & $ffprobeCmd.Source -v error -show_entries "format=duration,size" -show_entries "stream=width,height,r_frame_rate,avg_frame_rate" -of json $VideoPath
    if ($LASTEXITCODE -ne 0) {
        throw "ffprobe failed on $VideoPath"
    }
    $probe = $probeJson | ConvertFrom-Json
    if (-not $probe.streams -or $probe.streams.Count -lt 1) {
        throw "No video stream found in $VideoPath"
    }
    $stream = $probe.streams[0]
    $duration = [double]$probe.format.duration
    $width = [int]$stream.width
    $height = [int]$stream.height
    $fpsParts = ($stream.r_frame_rate -split "/")
    $fps = if ($fpsParts.Count -eq 2 -and [double]$fpsParts[1] -ne 0) {
        [double]$fpsParts[0] / [double]$fpsParts[1]
    } else {
        [double]$stream.r_frame_rate
    }
    if ([Math]::Abs($duration - $ExpectedDuration) -gt 0.1) {
        throw "Video duration mismatch for ${VideoPath}: got $duration, expected $ExpectedDuration"
    }
    if ($width -ne $ExpectedWidth -or $height -ne $ExpectedHeight) {
        throw "Video resolution mismatch for ${VideoPath}: got ${width}x${height}, expected ${ExpectedWidth}x${ExpectedHeight}"
    }
    if ([Math]::Abs($fps - $ExpectedFps) -gt 0.1) {
        throw "Video fps mismatch for ${VideoPath}: got $fps, expected $ExpectedFps"
    }
    return @{
        duration = $duration
        width = $width
        height = $height
        fps = $fps
    }
}

function Ensure-VideoFixture {
    param(
        [object]$Asset,
        [string]$DestinationPath
    )
    $expDuration = [double]$Asset.expected.duration_s
    $expWidth = [int]$Asset.expected.width
    $expHeight = [int]$Asset.expected.height
    $expFps = [int]$Asset.expected.fps

    if (Test-Path -LiteralPath $DestinationPath -PathType Leaf) {
        $meta = Test-VideoFixture -VideoPath $DestinationPath -ExpectedDuration $expDuration -ExpectedWidth $expWidth -ExpectedHeight $expHeight -ExpectedFps $expFps
        $sha = Get-FileSha256Lower -Path $DestinationPath
        Write-Host "[OK] Video fixture verified: $DestinationPath ($($meta.width)x$($meta.height), $($meta.fps)fps, $($meta.duration)s, sha256=$($sha.Substring(0, 12))...)"
        return
    }
    if ($CheckOnly) {
        throw "Missing generated video fixture in -CheckOnly mode: $DestinationPath"
    }

    $ffmpegCmd = Get-Command ffmpeg -ErrorAction SilentlyContinue
    if (-not $ffmpegCmd) {
        throw "ffmpeg not found on PATH; cannot generate $DestinationPath"
    }
    $winFontPath = "C:\Windows\Fonts\arialbd.ttf"
    if (-not (Test-Path -LiteralPath $winFontPath -PathType Leaf)) {
        throw "Required Windows font missing for ffmpeg drawtext: $winFontPath"
    }
    $ffmpegFont = "C\:/Windows/Fonts/arialbd.ttf"

    Ensure-Directory -Path (Split-Path -Parent $DestinationPath)
    $partPath = "$DestinationPath.part.mp4"
    if (Test-Path -LiteralPath $partPath) {
        Remove-Item -LiteralPath $partPath -Force
    }

    $filter = @(
        "color=c=#C8232C:s=${expWidth}x${expHeight}:d=2:r=${expFps},drawtext=fontfile='${ffmpegFont}':text='SCENE 1':fontcolor=white:fontsize=56:x=(w-text_w)/2:y=360,drawtext=fontfile='${ffmpegFont}':text='RED 42':fontcolor=white:fontsize=110:x=(w-text_w)/2:y=560[v0];"
        "color=c=#1E50B5:s=${expWidth}x${expHeight}:d=2:r=${expFps},drawtext=fontfile='${ffmpegFont}':text='SCENE 2':fontcolor=white:fontsize=56:x=(w-text_w)/2:y=360,drawtext=fontfile='${ffmpegFont}':text='BLUE 79':fontcolor=white:fontsize=110:x=(w-text_w)/2:y=560[v1];"
        "color=c=#1B7F3A:s=${expWidth}x${expHeight}:d=2:r=${expFps},drawtext=fontfile='${ffmpegFont}':text='SCENE 3':fontcolor=white:fontsize=56:x=(w-text_w)/2:y=360,drawtext=fontfile='${ffmpegFont}':text='GREEN 15':fontcolor=white:fontsize=110:x=(w-text_w)/2:y=560[v2];"
        "color=c=#C87A00:s=${expWidth}x${expHeight}:d=2:r=${expFps},drawtext=fontfile='${ffmpegFont}':text='SCENE 4':fontcolor=white:fontsize=56:x=(w-text_w)/2:y=360,drawtext=fontfile='${ffmpegFont}':text='AMBER 88':fontcolor=white:fontsize=110:x=(w-text_w)/2:y=560[v3];"
        "color=c=#6A2CA0:s=${expWidth}x${expHeight}:d=2:r=${expFps},drawtext=fontfile='${ffmpegFont}':text='SCENE 5':fontcolor=white:fontsize=56:x=(w-text_w)/2:y=360,drawtext=fontfile='${ffmpegFont}':text='PURPLE 63':fontcolor=white:fontsize=110:x=(w-text_w)/2:y=560[v4];"
        "[v0][v1][v2][v3][v4]concat=n=5:v=1:a=0[v]"
    ) -join ""

    Write-Host "[GEN] Generating $DestinationPath via ffmpeg -bitexact"
    & $ffmpegCmd.Source -y -bitexact -filter_complex $filter -map "[v]" -c:v libx264 -pix_fmt yuv420p -r $expFps -movflags +faststart $partPath
    if ($LASTEXITCODE -ne 0) {
        if (Test-Path -LiteralPath $partPath) {
            Remove-Item -LiteralPath $partPath -Force -ErrorAction SilentlyContinue
        }
        throw "ffmpeg failed with exit code $LASTEXITCODE"
    }

    $meta = Test-VideoFixture -VideoPath $partPath -ExpectedDuration $expDuration -ExpectedWidth $expWidth -ExpectedHeight $expHeight -ExpectedFps $expFps
    [System.IO.File]::Move($partPath, $DestinationPath, $true)
    $sha = Get-FileSha256Lower -Path $DestinationPath
    Write-Host "[OK] Generated & verified: $DestinationPath ($($meta.width)x$($meta.height), $($meta.fps)fps, $($meta.duration)s, sha256=$($sha.Substring(0, 12))...)"
}

function Invoke-Adb {
    param(
        [string]$Serial,
        [string[]]$AdbArgs
    )
    $adbCmd = Get-Command adb -ErrorAction SilentlyContinue
    if (-not $adbCmd) {
        throw "adb not found on PATH"
    }
    $fullArgs = @()
    if ($Serial -ne "") {
        $fullArgs += @("-s", $Serial)
    }
    $fullArgs += $AdbArgs
    $output = & $adbCmd.Source @fullArgs 2>&1
    if ($LASTEXITCODE -ne 0) {
        $text = ($output | Out-String).Trim()
        throw "adb $($fullArgs -join ' ') failed (exit=$LASTEXITCODE): $text"
    }
    return ($output | Out-String)
}

function Resolve-TargetDevice {
    param([string]$RequestedSerial)
    $adbCmd = Get-Command adb -ErrorAction SilentlyContinue
    if (-not $adbCmd) {
        throw "adb not found on PATH"
    }
    $lines = (& $adbCmd.Source devices) -split "`r?`n"
    $online = @()
    foreach ($line in $lines) {
        if ($line -match "^(\S+)\s+device\s*$") {
            $online += $Matches[1]
        }
    }
    if ($RequestedSerial -ne "") {
        if ($online -notcontains $RequestedSerial) {
            throw "Requested device '$RequestedSerial' is not online (online: $($online -join ', '))"
        }
        return $RequestedSerial
    }
    if ($online.Count -eq 0) {
        throw "No online ADB devices found"
    }
    if ($online.Count -gt 1) {
        throw "Multiple ADB devices online ($($online -join ', ')); specify -Device <serial>"
    }
    return $online[0]
}

function Get-DumpsysPackage {
    param([string]$Serial, [string]$PackageName)
    $dump = Invoke-Adb -Serial $Serial -AdbArgs @("shell", "dumpsys", "package", $PackageName)
    if ($dump -match "Unable to find package:" -or $dump -notmatch "Package \[$([regex]::Escape($PackageName))\]") {
        throw "Package not installed on device: $PackageName"
    }
    $versionCode = $null
    $versionName = $null
    if ($dump -match "versionCode=(\d+)") {
        $versionCode = [int]$Matches[1]
    }
    if ($dump -match "versionName=([^\s]+)") {
        $versionName = $Matches[1]
    }
    $perms = @{}
    foreach ($m in [regex]::Matches($dump, "(?m)^\s*([A-Za-z0-9_.]+):\s*granted=(true|false)\b")) {
        $perms[$m.Groups[1].Value] = ($m.Groups[2].Value -eq "true")
    }
    return @{
        version_code = $versionCode
        version_name = $versionName
        permissions = $perms
        raw = $dump
    }
}

# 1. Verify / prepare local APKs and assets
foreach ($app in $Manifest.apps) {
    $apkPath = Join-Path $ApksDir $app.filename
    Download-VerifiedFile -Url $app.url -DestinationPath $apkPath -ExpectedSha256 $app.sha256 -ExpectedSize ([long]$app.size)
}

$localAssetPaths = @{}
foreach ($asset in $Manifest.assets) {
    $assetPath = Join-Path $AssetsDir $asset.filename
    if ($asset.generated -eq $true) {
        Ensure-VideoFixture -Asset $asset -DestinationPath $assetPath
    } else {
        Download-VerifiedFile -Url $asset.url -DestinationPath $assetPath -ExpectedSha256 $asset.sha256 -ExpectedSize ([long]$asset.size)
    }
    $localAssetPaths[$asset.id] = $assetPath
}

if ($PushAssets) {
    $serial = Resolve-TargetDevice -RequestedSerial $Device
    Invoke-Adb -Serial $serial -AdbArgs @("shell", "mkdir", "-p", "/sdcard/Download/MobileUseBench") | Out-Null
    foreach ($asset in $Manifest.assets) {
        $localPath = $localAssetPaths[$asset.id]
        $remotePath = $asset.device_path
        Write-Host "[PUSH] $localPath -> $remotePath"
        Invoke-Adb -Serial $serial -AdbArgs @("push", $localPath, $remotePath) | Out-Null
    }
}

if (-not $CheckOnly) {
    Write-Host "[DONE] Local cache preparation complete ($CacheDir)."
    exit 0
}

# 2. CheckOnly: verify device, 5 installed packages, privacy/permission guards, on-device assets, probe.apk, and /health
$serial = Resolve-TargetDevice -RequestedSerial $Device
$abi = (Invoke-Adb -Serial $serial -AdbArgs @("shell", "getprop", "ro.product.cpu.abi")).Trim()
$abilist = (Invoke-Adb -Serial $serial -AdbArgs @("shell", "getprop", "ro.product.cpu.abilist")).Trim()
$sdkText = (Invoke-Adb -Serial $serial -AdbArgs @("shell", "getprop", "ro.build.version.sdk")).Trim()
$sdk = [int]$sdkText
if ($abi -ne "arm64-v8a" -and $abilist -notmatch "\barm64-v8a\b") {
    throw "Unsupported device ABI: abi='$abi', abilist='$abilist' (expected arm64-v8a)"
}
if ($sdk -lt 36) {
    throw "Unsupported Android SDK API level: $sdk (expected >= 36)"
}
Write-Host "[OK] Device $serial online (abi=$abi, sdk=$sdk)"

foreach ($app in $Manifest.apps) {
    $pkg = $app.package
    $info = Get-DumpsysPackage -Serial $serial -PackageName $pkg
    if ($info.version_name -ne $app.version_name -or $info.version_code -ne [int]$app.version_code) {
        throw "Package version mismatch for ${pkg}: got $($info.version_name) ($($info.version_code)), expected $($app.version_name) ($($app.version_code))"
    }
    if ($pkg -eq "org.fossify.calendar") {
        foreach ($perm in @("android.permission.READ_CALENDAR", "android.permission.WRITE_CALENDAR")) {
            if ($info.permissions.ContainsKey($perm) -and $info.permissions[$perm] -eq $true) {
                throw "PRIVACY GUARD FAILED: $pkg has $perm granted=true! Must remain granted=false."
            }
        }
        Write-Host "[OK] Privacy guard verified: $pkg READ_CALENDAR/WRITE_CALENDAR granted=false"
    }
    if ($pkg -eq "net.gsantner.markor") {
        $appops = Invoke-Adb -Serial $serial -AdbArgs @("shell", "cmd", "appops", "get", $pkg, "MANAGE_EXTERNAL_STORAGE")
        if ($appops -notmatch ":\s*allow\b") {
            throw "Markor MANAGE_EXTERNAL_STORAGE is not allowed: $($appops.Trim())"
        }
        Write-Host "[OK] Markor MANAGE_EXTERNAL_STORAGE=allow"
    }
    Write-Host "[OK] App $pkg == $($info.version_name) ($($info.version_code))"
}

# Check on-device assets in /sdcard/Download/MobileUseBench/
foreach ($asset in $Manifest.assets) {
    $remotePath = $asset.device_path
    $localPath = $localAssetPaths[$asset.id]
    $expectedSha = if ($asset.generated -eq $true) {
        Get-FileSha256Lower -Path $localPath
    } else {
        $asset.sha256.ToLowerInvariant()
    }
    $remoteOut = Invoke-Adb -Serial $serial -AdbArgs @("shell", "sha256sum", $remotePath)
    if ($remoteOut -notmatch "^([0-9a-fA-F]{64})\s+") {
        throw "Failed to checksum remote asset ${remotePath}: $($remoteOut.Trim())"
    }
    $remoteSha = $Matches[1].ToLowerInvariant()
    if ($remoteSha -ne $expectedSha) {
        throw "Remote asset SHA-256 mismatch at ${remotePath}: got $remoteSha, expected $expectedSha"
    }
    Write-Host "[OK] Device asset verified: $remotePath (sha256=$($remoteSha.Substring(0, 12))...)"
}

# Check companion com.mobileuse.probe and READ_TASKS/WRITE_TASKS
$probePkg = $Manifest.companion.package
$probeInfo = Get-DumpsysPackage -Serial $serial -PackageName $probePkg
foreach ($perm in $Manifest.companion.required_permissions) {
    if (-not ($probeInfo.permissions.ContainsKey($perm) -and $probeInfo.permissions[$perm] -eq $true)) {
        throw "Companion $probePkg missing granted permission: $perm"
    }
}
Write-Host "[OK] Companion $probePkg installed with READ_TASKS & WRITE_TASKS granted"

# Check /health endpoint
try {
    $healthResp = Invoke-WebRequest -Uri $HealthUrl -Method Get -TimeoutSec 5 -UseBasicParsing
    if ([int]$healthResp.StatusCode -ne 200) {
        throw "Health endpoint $HealthUrl returned HTTP $([int]$healthResp.StatusCode)"
    }
    $healthJson = $healthResp.Content | ConvertFrom-Json
    if ($healthJson.status -ne "ok") {
        throw "Health status is not 'ok': $($healthResp.Content)"
    }
    Write-Host "[OK] Service healthy ($HealthUrl): release=$($healthJson.release_version) contract=$($healthJson.contract_version) instance=$($healthJson.service_instance_id)"
} catch {
    throw "Health check failed for ${HealthUrl}: $($_.Exception.Message)"
}

Write-Host "[PASS] All benchmark preflight checks passed."
