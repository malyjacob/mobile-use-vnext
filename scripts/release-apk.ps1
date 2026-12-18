# Shared by the APK build and the phone release verifier.
function Get-ReleaseCertFingerprint {
    param([string]$Repository)
    $pin = Get-Content -LiteralPath (Join-Path $Repository 'release/release-signing.json') -Raw | ConvertFrom-Json
    $fingerprint = [string]$pin.android_signing_cert_sha256
    if ($fingerprint -cnotmatch '^[0-9a-f]{64}$') {
        throw 'release/release-signing.json must pin one lowercase SHA-256 certificate fingerprint.'
    }
    return $fingerprint
}

function Get-EmbeddedArtifactPaths {
    return [ordered]@{
        'libdevice_service.so' = 'lib/arm64-v8a/libdevice_service.so'
        'libdevice_mcp.so' = 'lib/arm64-v8a/libdevice_mcp.so'
        'u2.jar' = 'assets/shizuku/u2.jar'
        'applist.dex' = 'assets/shizuku/applist.dex'
    }
}

function Get-FixedArtifactHashes {
    param([string]$Repository)
    $sources = @{
        'u2.jar' = @{ Path = 'internal/android/device.go'; Constant = 'U2JarSHA256' }
        'applist.dex' = @{ Path = 'internal/android/applist.go'; Constant = 'AppListDexSHA256' }
    }
    $hashes = @{}
    foreach ($name in $sources.Keys) {
        $source = $sources[$name]
        $text = [IO.File]::ReadAllText((Join-Path $Repository $source.Path))
        if ($text -cnotmatch ($source.Constant + '\s*=\s*"([0-9a-f]{64})"')) {
            throw "$($source.Path) does not declare $($source.Constant)."
        }
        $hashes[$name] = $Matches[1]
    }
    return $hashes
}

function Get-ReleaseCatalog {
    param([string]$Repository)
    $previous = @{
        GOEXPERIMENT = $env:GOEXPERIMENT
        CGO_ENABLED = $env:CGO_ENABLED
        GOOS = $env:GOOS
        GOARCH = $env:GOARCH
    }
    Push-Location $Repository
    try {
        $env:GOEXPERIMENT = 'jsonv2'
        $env:CGO_ENABLED = '0'
        $env:GOOS = $null
        $env:GOARCH = $null
        $output = @(& go run ./scripts/toolcatalog)
        if ($LASTEXITCODE -ne 0 -or $output.Count -ne 1) {
            throw 'Tool catalog command did not print one fingerprint object.'
        }
        $catalog = $output[0] | ConvertFrom-Json
        if ([int]$catalog.count -lt 1 -or [string]$catalog.sha256 -cnotmatch '^[0-9a-f]{64}$') {
            throw 'Tool catalog command printed an invalid fingerprint.'
        }
        return $catalog
    } finally {
        foreach ($key in $previous.Keys) {
            [Environment]::SetEnvironmentVariable($key, $previous[$key], 'Process')
        }
        Pop-Location
    }
}

function Get-ReleaseSourceState {
    param([string]$Repository)
    $commit = @(& git -C $Repository rev-parse HEAD)
    if ($LASTEXITCODE -ne 0 -or $commit.Count -ne 1 -or $commit[0] -cnotmatch '^[0-9a-f]{40}$') {
        throw 'git rev-parse HEAD failed.'
    }
    $changes = @(& git -C $Repository status --porcelain)
    if ($LASTEXITCODE -ne 0) {
        throw 'git status --porcelain failed.'
    }
    return [pscustomobject]@{ Commit = $commit[0]; Dirty = ($changes.Count -gt 0) }
}

function Write-ReleaseJson {
    param([string]$Path, $Value)
    $json = $Value | ConvertTo-Json -Depth 8
    [IO.File]::WriteAllText($Path, $json.TrimEnd() + "`n", [Text.UTF8Encoding]::new($false))
}

function Invoke-ReleaseAndroidTool {
    param([string]$Executable, [string[]]$ToolArguments)
    & $Executable @ToolArguments
    if ($LASTEXITCODE -ne 0) {
        throw "$([IO.Path]::GetFileName($Executable)) exited with code $LASTEXITCODE."
    }
}

function Get-ReleaseZipEntrySha256 {
    param($Entry)
    $sha = [Security.Cryptography.SHA256]::Create()
    $stream = $Entry.Open()
    try {
        return [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '').ToLowerInvariant()
    } finally {
        $stream.Dispose()
        $sha.Dispose()
    }
}

function Assert-ReleaseApk {
    param(
        [string]$Apk,
        [string]$BuildTools,
        [string]$Repository,
        $Expected,
        [string]$SigningFingerprint
    )
    $certificate = @(Invoke-ReleaseAndroidTool (Join-Path $BuildTools 'apksigner.bat') @('verify', '--print-certs', $Apk))
    $signers = @($certificate | Where-Object { $_ -match '^Signer #\d+ certificate SHA-256 digest:' })
    if ($signers.Count -ne 1 -or $signers[0] -cnotmatch '^Signer #1 certificate SHA-256 digest: ([0-9a-f]{64})$' -or
            $Matches[1] -cne $SigningFingerprint -or $SigningFingerprint -cne (Get-ReleaseCertFingerprint $Repository)) {
        throw 'APK signing certificate does not match the release pin and manifest.'
    }

    $badging = @(Invoke-ReleaseAndroidTool (Join-Path $BuildTools 'aapt2.exe') @('dump', 'badging', $Apk))
    $package = @($badging | Where-Object { $_ -clike 'package:*' })
    $nativeCode = @($badging | Where-Object { $_ -clike 'native-code:*' })
    $expectedPackage = "package: name='com.mobileuse.vnext' versionCode='$($Expected.android_version_code)' versionName='$($Expected.release_version)' "
    if ($package.Count -ne 1 -or -not $package[0].StartsWith($expectedPackage, [StringComparison]::Ordinal) -or
            $nativeCode.Count -ne 1 -or $nativeCode[0] -cne "native-code: 'arm64-v8a'") {
        throw 'APK package, Android version or ABI does not match the release.'
    }
    $xml = (Invoke-ReleaseAndroidTool (Join-Path $BuildTools 'aapt2.exe') @('dump', 'xmltree', '--file', 'AndroidManifest.xml', $Apk)) -join "`n"
    if ($xml -cnotmatch '(?m):debuggable\(0x[0-9a-f]+\)=false$' -or $badging -ccontains 'application-debuggable') {
        throw 'APK must explicitly set android:debuggable="false".'
    }
    if ($xml -cnotmatch '(?m):extractNativeLibs\(0x[0-9a-f]+\)=true$' -or
            $xml -cnotmatch '(?m):name\(0x[0-9a-f]+\)="moe\.shizuku\.client\.V3_SUPPORT"[^\n]*\n\s+A: [^\n]*:value\(0x[0-9a-f]+\)=true$' -or
            $xml -cnotmatch '"moe\.shizuku\.manager\.permission\.API_V23"' -or
            $xml -cnotmatch '"rikka\.shizuku\.ShizukuProvider"' -or
            $xml -cnotmatch ':authorities\(0x[0-9a-f]+\)="com\.mobileuse\.vnext\.shizuku"') {
        throw 'APK manifest is missing the pinned Shizuku configuration or native extraction flag.'
    }
    Invoke-ReleaseAndroidTool (Join-Path $BuildTools 'zipalign.exe') @('-c', '-P', '16', '4', $Apk) | Out-Null

    $paths = Get-EmbeddedArtifactPaths
    $listing = @(Invoke-ReleaseAndroidTool (Join-Path $BuildTools 'aapt.exe') @('list', '-v', $Apk))
    foreach ($name in @('libdevice_service.so', 'libdevice_mcp.so')) {
        $pattern = '\s' + [regex]::Escape($paths[$name]) + '$'
        $lines = @($listing | Where-Object { $_ -cmatch $pattern })
        if ($lines.Count -ne 1 -or $lines[0] -cnotmatch '^\s*\d+\s+Stored\s+') {
            throw "APK native entry is missing, duplicated or not STORED: $name."
        }
    }

    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [IO.Compression.ZipFile]::OpenRead($Apk)
    try {
        $nativeEntries = @($archive.Entries | Where-Object { $_.FullName -cmatch '^lib[/\\].+[^/\\]$' })
        if ($nativeEntries.Count -ne 2) {
            throw 'APK must contain exactly the two arm64-v8a native entries.'
        }
        foreach ($entryName in @('classes.dex', 'assets/ui/index.html', 'assets/self-deploy/manifest.json') + @($paths.Values)) {
            if (@($archive.Entries | Where-Object { $_.FullName -ceq $entryName }).Count -ne 1) {
                throw "APK entry is missing or duplicated: $entryName."
            }
        }
        $reader = [IO.StreamReader]::new($archive.GetEntry('assets/self-deploy/manifest.json').Open())
        try {
            $embedded = $reader.ReadToEnd() | ConvertFrom-Json
        } finally {
            $reader.Dispose()
        }
        if ($embedded.maintenance_evidence -isnot [bool] -or $embedded.maintenance_evidence -ne $Expected.maintenance_evidence -or
                $embedded.release_version -cne $Expected.release_version -or
                $embedded.contract_version -ne $Expected.contract_version -or
                $embedded.android_version_code -ne $Expected.android_version_code -or
                $embedded.source_commit -cne $Expected.source_commit -or $embedded.abi -cne 'arm64-v8a' -or
                $embedded.tool_catalog.count -ne $Expected.tool_catalog.count -or
                $embedded.tool_catalog.sha256 -cne $Expected.tool_catalog.sha256) {
            throw 'APK embedded manifest does not match the expected release, source, ABI or tool catalog.'
        }
        if (@($embedded.artifacts).Count -ne $paths.Count) {
            throw 'APK embedded manifest must list four payloads.'
        }
        $pinned = Get-FixedArtifactHashes $Repository
        foreach ($name in $paths.Keys) {
            $records = @($embedded.artifacts | Where-Object { $_.name -ceq $name })
            $entry = $archive.GetEntry($paths[$name])
            $hash = Get-ReleaseZipEntrySha256 $entry
            if ($records.Count -ne 1 -or $records[0].bytes -ne $entry.Length -or $records[0].sha256 -cne $hash) {
                throw "APK embedded payload mismatch: $name."
            }
            if ($pinned.ContainsKey($name) -and $pinned[$name] -cne $hash) {
                throw "APK payload differs from the fixed Go artifact digest: $name."
            }
        }
    } finally {
        $archive.Dispose()
    }
}
