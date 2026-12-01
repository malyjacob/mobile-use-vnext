# Builds the diagnostic probe APK: pinned Shizuku dependencies -> current Go
# sources -> aapt2/aidl/javac/d8 -> aligned, signed, verified APK. Outputs stay
# under the ignored android-control/build-probe tree. The probe is not a release
# artifact and is never part of build/release.
param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0',
    [string]$BuildToolsVersion = '36.0.0'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

function Invoke-Tool {
    param([string]$Executable, [string[]]$ToolArguments)
    & $Executable @ToolArguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable exited with code $LASTEXITCODE"
    }
}

$repository = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\..'))
$androidControl = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$buildRoot = [System.IO.Path]::GetFullPath((Join-Path $androidControl 'build-probe'))
if ((Split-Path -Parent $buildRoot) -ne $androidControl) {
    throw "Refusing to use an output directory outside android-control: $buildRoot"
}

$androidJar = Join-Path $SdkRoot "platforms/$Platform/android.jar"
$buildTools = Join-Path $SdkRoot "build-tools/$BuildToolsVersion"
$javaBin = Join-Path $JdkRoot 'bin'
$annotationJar = Join-Path $repository 'third_party/shizuku-api/13.1.5/annotation-1.3.0.jar'
$dependencyManifest = Join-Path $repository 'third_party/shizuku-api/13.1.5/manifest.json'
foreach ($required in @(
        $androidJar,
        (Join-Path $javaBin 'javac.exe'),
        (Join-Path $javaBin 'jar.exe'),
        (Join-Path $javaBin 'keytool.exe'),
        (Join-Path $buildTools 'aapt2.exe'),
        (Join-Path $buildTools 'aidl.exe'),
        (Join-Path $buildTools 'd8.bat'),
        (Join-Path $buildTools 'zipalign.exe'),
        (Join-Path $buildTools 'apksigner.bat'),
        $dependencyManifest,
        $annotationJar)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required build input is missing: $required"
    }
}

# ---------------------------------------------------------------- pinned inputs
$dependencies = Get-Content -LiteralPath $dependencyManifest -Raw | ConvertFrom-Json
$dependencyDirectory = Split-Path -Parent $dependencyManifest
$aarJars = @()
foreach ($artifact in $dependencies.artifacts) {
    $path = Join-Path $dependencyDirectory ([string]$artifact.name)
    if (-not (Test-Path -LiteralPath $path -PathType Leaf)) {
        throw "Pinned dependency is missing: $path"
    }
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $path).Hash.ToLowerInvariant()
    $bytes = (Get-Item -LiteralPath $path).Length
    if ($hash -ne [string]$artifact.sha256 -or $bytes -ne [int]$artifact.bytes) {
        throw "Pinned dependency does not match manifest: $path"
    }
    if ([string]$artifact.name -like '*.aar') {
        $aarJars += @{ Name = [string]$artifact.name; Path = $path }
    }
}

$versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
$releaseVersion = [string]$versions.release_version
$probeVersionName = "$releaseVersion-probe"

# ---------------------------------------------------------------- clean outputs
$work = Join-Path $buildRoot 'work'
$depsDirectory = Join-Path $work 'deps'
$classesDirectory = Join-Path $work 'classes'
$generatedDirectory = Join-Path $work 'generated'
$dexDirectory = Join-Path $work 'dex'
$apkDirectory = Join-Path $buildRoot 'apk'
$libDirectory = Join-Path $apkDirectory 'lib/arm64-v8a'
$signingDirectory = Join-Path $buildRoot 'signing'
$apk = Join-Path $buildRoot 'probe.apk'
foreach ($directory in @($work, $depsDirectory, $classesDirectory, $generatedDirectory,
        $dexDirectory, $apkDirectory, $libDirectory)) {
    if (Test-Path -LiteralPath $directory) {
        Remove-Item -LiteralPath $directory -Recurse -Force
    }
}
if (Test-Path -LiteralPath $apk) {
    Remove-Item -LiteralPath $apk -Force
}
New-Item -ItemType Directory -Path $depsDirectory, $classesDirectory, $generatedDirectory,
    $dexDirectory, $libDirectory, $signingDirectory -Force | Out-Null

# ---------------------------------------------------------------- Go artifacts
& (Join-Path $repository 'scripts/build.ps1') -Output (Join-Path $buildRoot 'native')
if ($LASTEXITCODE -ne 0) {
    throw 'Go build failed.'
}
Copy-Item -LiteralPath (Join-Path $buildRoot 'native/device-service') `
    -Destination (Join-Path $libDirectory 'libdevice_service.so') -Force
Copy-Item -LiteralPath (Join-Path $buildRoot 'native/device-mcp') `
    -Destination (Join-Path $libDirectory 'libdevice_mcp.so') -Force

$previousEnvironment = @{
    GOEXPERIMENT = $env:GOEXPERIMENT
    CGO_ENABLED  = $env:CGO_ENABLED
    GOOS         = $env:GOOS
    GOARCH       = $env:GOARCH
}
try {
    $env:GOEXPERIMENT = 'jsonv2'
    $env:CGO_ENABLED = '0'
    $env:GOOS = 'linux'
    $env:GOARCH = 'arm64'
    Push-Location $repository
    try {
        & go build -trimpath -buildvcs=false -o (Join-Path $libDirectory 'libunixprobe.so') `
            ./android-control/runtime-probe/go/unixprobe
        if ($LASTEXITCODE -ne 0) {
            throw 'unixprobe build failed.'
        }
    } finally {
        Pop-Location
    }
} finally {
    foreach ($name in $previousEnvironment.Keys) {
        if ($null -eq $previousEnvironment[$name]) {
            Remove-Item "Env:$name" -ErrorAction SilentlyContinue
        } else {
            Set-Item "Env:$name" $previousEnvironment[$name]
        }
    }
}

# ELF sanity: magic plus AArch64 machine field, then the hashes recorded for the run.
foreach ($binary in (Get-ChildItem -LiteralPath $libDirectory -File)) {
    $bytes = [System.IO.File]::ReadAllBytes($binary.FullName)
    if ($bytes.Length -lt 20 -or $bytes[0] -ne 0x7F -or $bytes[1] -ne 0x45 -or
            $bytes[2] -ne 0x4C -or $bytes[3] -ne 0x46) {
        throw "Not an ELF file: $($binary.FullName)"
    }
    $machine = [int]$bytes[18] -bor ([int]$bytes[19] -shl 8)
    if ($machine -ne 0xB7) {
        throw "ELF is not AArch64: $($binary.FullName)"
    }
    $hash = (Get-FileHash -Algorithm SHA256 -LiteralPath $binary.FullName).Hash.ToLowerInvariant()
    Write-Output ("elf {0} bytes={1} sha256={2}" -f $binary.Name, $binary.Length, $hash)
}

# ---------------------------------------------------------------- dependency jars
Add-Type -AssemblyName System.IO.Compression.FileSystem
$classesJars = @()
foreach ($aar in $aarJars) {
    $destination = Join-Path $depsDirectory ([System.IO.Path]::GetFileNameWithoutExtension($aar.Name))
    [System.IO.Compression.ZipFile]::ExtractToDirectory($aar.Path, $destination)
    $classesJar = Join-Path $destination 'classes.jar'
    if (-not (Test-Path -LiteralPath $classesJar -PathType Leaf)) {
        throw "AAR has no classes.jar: $($aar.Path)"
    }
    $classesJars += $classesJar
}

# ---------------------------------------------------------------- AIDL, javac, dex
$aidlRoot = Join-Path $PSScriptRoot 'app/src/main/aidl'
Invoke-Tool (Join-Path $buildTools 'aidl.exe') @(
    '-I', $aidlRoot, '-I', (Join-Path $SdkRoot "platforms/$Platform"), '-o', $generatedDirectory,
    (Join-Path $aidlRoot 'com/mobileuse/vnext/probe/IProbeUserService.aidl'))

$sourceFiles = @(Get-ChildItem -LiteralPath (Join-Path $PSScriptRoot 'app/src/main/java') `
        -Filter '*.java' -Recurse -File | Select-Object -ExpandProperty FullName)
$generatedSources = @(Get-ChildItem -LiteralPath $generatedDirectory -Filter '*.java' -Recurse -File |
        Select-Object -ExpandProperty FullName)
if ($sourceFiles.Count -eq 0 -or $generatedSources.Count -eq 0) {
    throw 'Probe Java sources or generated AIDL sources are missing.'
}
$classpath = (@($androidJar, $annotationJar) + $classesJars) -join ';'
Invoke-Tool (Join-Path $javaBin 'javac.exe') (
    @('--release', '8', '-encoding', 'UTF-8', '-classpath', $classpath,
        '-d', $classesDirectory) + $sourceFiles + $generatedSources)

$classesJar = Join-Path $work 'probe-classes.jar'
Invoke-Tool (Join-Path $javaBin 'jar.exe') @(
    '--create', '--file', $classesJar, '--no-manifest', '-C', $classesDirectory, '.')
Invoke-Tool (Join-Path $buildTools 'd8.bat') (
    @('--lib', $androidJar, '--min-api', '36', '--output', $dexDirectory, $classesJar) + $classesJars)

# ---------------------------------------------------------------- APK assembly
$baseApk = Join-Path $work 'base.apk'
Invoke-Tool (Join-Path $buildTools 'aapt2.exe') @(
    'link', '-o', $baseApk, '-I', $androidJar,
    '--manifest', (Join-Path $PSScriptRoot 'app/src/main/AndroidManifest.xml'),
    '--version-code', '1', '--version-name', $probeVersionName)

$archive = [System.IO.Compression.ZipFile]::Open($baseApk, 'Update')
try {
    [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
        $archive, (Join-Path $dexDirectory 'classes.dex'), 'classes.dex',
        [System.IO.Compression.CompressionLevel]::Optimal) | Out-Null
    foreach ($library in (Get-ChildItem -LiteralPath $libDirectory -File)) {
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $archive, $library.FullName, "lib/arm64-v8a/$($library.Name)",
            [System.IO.Compression.CompressionLevel]::NoCompression) | Out-Null
    }
} finally {
    $archive.Dispose()
}

$alignedApk = Join-Path $work 'aligned.apk'
Invoke-Tool (Join-Path $buildTools 'zipalign.exe') @('-f', '-P', '16', '4', $baseApk, $alignedApk)

$keystore = Join-Path $signingDirectory 'probe.keystore'
if (-not (Test-Path -LiteralPath $keystore)) {
    Invoke-Tool (Join-Path $javaBin 'keytool.exe') @(
        '-genkeypair', '-keystore', $keystore, '-alias', 'probe',
        '-storepass', 'android', '-keypass', 'android', '-keyalg', 'RSA',
        '-keysize', '2048', '-validity', '3650', '-dname', 'CN=Mobile Use Probe Development')
}
Invoke-Tool (Join-Path $buildTools 'apksigner.bat') @(
    'sign', '--ks', $keystore, '--ks-key-alias', 'probe',
    '--ks-pass', 'pass:android', '--key-pass', 'pass:android', '--out', $apk, $alignedApk)
Invoke-Tool (Join-Path $buildTools 'apksigner.bat') @('verify', '--verbose', '--print-certs', $apk)
Invoke-Tool (Join-Path $buildTools 'zipalign.exe') @('-c', '-P', '16', '-v', '4', $apk)

# ---------------------------------------------------------------- APK assertions
$archive = [System.IO.Compression.ZipFile]::OpenRead($apk)
try {
    $libraries = @($archive.Entries | Where-Object { $_.FullName -like 'lib/*/*.so' })
    if ($libraries.Count -ne 3) {
        throw "Probe APK must carry exactly three native entries; found $($libraries.Count)."
    }
    foreach ($entry in $libraries) {
        if ($entry.FullName -notlike 'lib/arm64-v8a/*') {
            throw "Probe APK carries a non-arm64 native entry: $($entry.FullName)"
        }
        if ($entry.CompressedLength -ne $entry.Length) {
            throw "Probe native entry is not STORED: $($entry.FullName)"
        }
    }
    if ($null -eq $archive.GetEntry('classes.dex')) {
        throw 'Probe APK has no classes.dex.'
    }
} finally {
    $archive.Dispose()
}

$badging = (& (Join-Path $buildTools 'aapt2.exe') dump badging $apk) -join "`n"
if ($LASTEXITCODE -ne 0) {
    throw 'aapt2 dump badging failed.'
}
if ($badging -notmatch "native-code: 'arm64-v8a'") {
    throw 'Probe APK does not declare the arm64-v8a native code.'
}
if ($badging -match 'application-debuggable') {
    throw 'Probe APK is debuggable.'
}
if ($badging -notmatch "package: name='com.mobileuse.vnext.probe'") {
    throw 'Probe APK package name is unexpected.'
}
$xmltree = (& (Join-Path $buildTools 'aapt2.exe') dump xmltree --file AndroidManifest.xml $apk) -join "`n"
if ($LASTEXITCODE -ne 0) {
    throw 'aapt2 dump xmltree failed.'
}
if ($xmltree -notmatch 'extractNativeLibs\(0x[0-9a-f]+\)=true') {
    throw 'Probe APK does not set android:extractNativeLibs="true".'
}
if ($xmltree -notmatch 'debuggable\(0x[0-9a-f]+\)=false') {
    throw 'Probe APK manifest is not explicitly non-debuggable.'
}
foreach ($requiredAttribute in @(
        'rikka.shizuku.ShizukuProvider',
        'com.mobileuse.vnext.probe.shizuku',
        'moe.shizuku.manager.permission.API_V23',
        'moe.shizuku.client.V3_SUPPORT')) {
    if ($xmltree -notmatch [regex]::Escape($requiredAttribute)) {
        throw "Probe APK manifest is missing the self-written attribute: $requiredAttribute"
    }
}

$apkHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $apk).Hash.ToLowerInvariant()
Write-Output "Probe APK: $apk"
Write-Output ("Probe APK sha256={0} bytes={1} version={2} versionCode=1" -f $apkHash, (Get-Item -LiteralPath $apk).Length, $probeVersionName)