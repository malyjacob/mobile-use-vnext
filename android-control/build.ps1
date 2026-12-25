param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0',
    [string]$BuildToolsVersion = '36.0.0',
    [string]$Keystore = '',
    [string]$KeyAlias = '',
    [switch]$MaintenanceEvidence
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$repository = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
. (Join-Path $repository 'scripts/release-apk.ps1')

# Validate the explicit release identity before invoking build tools or touching outputs.
if ($Keystore -eq '') { $Keystore = [Environment]::GetEnvironmentVariable('MOBILE_USE_RELEASE_KEYSTORE', 'User') }
if ($KeyAlias -eq '') { $KeyAlias = [Environment]::GetEnvironmentVariable('MOBILE_USE_RELEASE_KEY_ALIAS', 'User') }
$passwordVariable = 'MOBILE_USE_RELEASE_KEYSTORE_PASS'
$signingPassword = [Environment]::GetEnvironmentVariable($passwordVariable, 'User')
if ([string]::IsNullOrWhiteSpace($Keystore) -or [string]::IsNullOrWhiteSpace($KeyAlias) -or
        [string]::IsNullOrEmpty($signingPassword)) {
    throw 'Formal release signing inputs are required. Set the three MOBILE_USE_RELEASE_KEY* user environment variables.'
}
if (-not (Test-Path -LiteralPath $Keystore -PathType Leaf)) {
    throw 'The formal release keystore file does not exist.'
}
$keyFile = Get-Item -LiteralPath $Keystore -Force
if ($keyFile.FullName.StartsWith($repository + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or
        $keyFile.Name -ieq 'debug.keystore' -or ($keyFile.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
    throw 'Formal release signing requires a keystore outside the repository.'
}
$signingFingerprint = Get-ReleaseCertFingerprint $repository

$appDirectory = Join-Path $PSScriptRoot 'app/src/main'
$webDirectory = Join-Path $PSScriptRoot 'web'
$buildDirectory = Join-Path $PSScriptRoot 'build'
$workDirectory = Join-Path $buildDirectory 'work'
$packageAssetsDirectory = Join-Path $workDirectory 'assets'
$webAssetsDirectory = Join-Path $buildDirectory 'web-assets'
$dependenciesDirectory = Join-Path $workDirectory 'dependencies'
$nativeBuildDirectory = Join-Path $workDirectory 'native'
$classesDirectory = Join-Path $workDirectory 'classes'
$generatedDirectory = Join-Path $workDirectory 'generated'
$dexDirectory = Join-Path $workDirectory 'dex'
$androidJar = Join-Path $SdkRoot "platforms/$Platform/android.jar"
$buildTools = Join-Path $SdkRoot "build-tools/$BuildToolsVersion"
$javaBin = Join-Path $JdkRoot 'bin'
$apk = Join-Path $buildDirectory 'control.apk'
$dependencyManifest = Join-Path $repository 'third_party/shizuku-api/13.1.5/manifest.json'
$annotationJar = Join-Path $repository 'third_party/shizuku-api/13.1.5/annotation-1.3.0.jar'

foreach ($required in @($androidJar, (Join-Path $javaBin 'javac.exe'), (Join-Path $javaBin 'jar.exe'), (Join-Path $javaBin 'keytool.exe'),
        (Join-Path $SdkRoot "platforms/$Platform/framework.aidl"), $dependencyManifest, $annotationJar,
        (Join-Path $buildTools 'aapt.exe'), (Join-Path $buildTools 'aapt2.exe'),
        (Join-Path $buildTools 'aidl.exe'), (Join-Path $buildTools 'd8.bat'),
        (Join-Path $buildTools 'zipalign.exe'), (Join-Path $buildTools 'apksigner.bat'))) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) { throw "Required build input is missing: $required" }
}
if (-not (Get-Command node -ErrorAction SilentlyContinue) -or -not (Get-Command pnpm -ErrorAction SilentlyContinue)) {
    throw '前端构建需要 Node 24 与 pnpm 11。'
}

& (Join-Path $repository 'scripts/generate-version.ps1') -Check
if ($LASTEXITCODE -ne 0) { throw 'Generated version files are stale.' }
$versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
$source = Get-ReleaseSourceState $repository
if ($source.Dirty) { throw 'A formally signed APK requires a clean committed source tree.' }

$previousPassword = $env:MOBILE_USE_RELEASE_KEYSTORE_PASS
try {
    $env:MOBILE_USE_RELEASE_KEYSTORE_PASS = $signingPassword
    $keytoolArguments = @('-J-Duser.language=en', '-J-Duser.country=US', '-list', '-v', '-storetype', 'PKCS12',
        '-keystore', $keyFile.FullName, '-alias', $KeyAlias, '-storepass:env', $passwordVariable)
    $certificate = @(& (Join-Path $javaBin 'keytool.exe') @keytoolArguments 2>$null)
    if ($LASTEXITCODE -ne 0) { throw 'The formal PKCS12 keystore or alias could not be opened.' }
    $digestLines = @($certificate | Where-Object { $_ -cmatch '^\s*SHA256:\s*(?:[0-9A-F]{2}:){31}[0-9A-F]{2}\s*$' })
    if ($digestLines.Count -ne 1 -or ($digestLines[0].Trim().Substring(7).Trim().Replace(':', '').ToLowerInvariant()) -cne $signingFingerprint) {
        throw 'The configured keystore certificate does not match the formal release pin.'
    }
} finally {
    $env:MOBILE_USE_RELEASE_KEYSTORE_PASS = $previousPassword
}
$catalog = Get-ReleaseCatalog $repository

# These paths are fixed children of the Android project's output tree.
foreach ($outputPath in @($buildDirectory, $workDirectory, $webAssetsDirectory, $apk)) {
    if (Test-Path -LiteralPath $outputPath) {
        $existing = Get-Item -LiteralPath $outputPath -Force
        if ($existing.FullName -ne [IO.Path]::GetFullPath($outputPath) -or
                ($existing.Attributes -band [IO.FileAttributes]::ReparsePoint)) {
            throw "Refusing to clean redirected build output: $outputPath"
        }
    }
}
foreach ($directory in @($workDirectory, $webAssetsDirectory)) {
    if (Test-Path -LiteralPath $directory -PathType Container) {
        # Directory.Delete removes junctions as links instead of following them.
        [IO.Directory]::Delete($directory, $true)
    }
}
if (Test-Path -LiteralPath $apk) { Remove-Item -LiteralPath $apk -Force }
New-Item -ItemType Directory -Path $classesDirectory, $generatedDirectory, $dexDirectory,
    $webAssetsDirectory, $dependenciesDirectory, $nativeBuildDirectory,
    (Join-Path $packageAssetsDirectory 'shizuku'), (Join-Path $packageAssetsDirectory 'self-deploy') -Force | Out-Null

& pnpm --dir $webDirectory install --frozen-lockfile
if ($LASTEXITCODE -ne 0) { throw 'pnpm install --frozen-lockfile failed.' }
& pnpm --dir $webDirectory build
if ($LASTEXITCODE -ne 0) { throw 'pnpm build failed.' }
$ui = Join-Path $webAssetsDirectory 'ui'
$uiAssets = Join-Path $ui 'assets'
if (-not (Test-Path -LiteralPath (Join-Path $ui 'index.html') -PathType Leaf) -or
        -not (Test-Path -LiteralPath $uiAssets -PathType Container) -or
        -not (Get-ChildItem -LiteralPath $uiAssets -Filter '*.js' -File) -or
        -not (Get-ChildItem -LiteralPath $uiAssets -Filter '*.css' -File) -or
        (Get-ChildItem -LiteralPath $ui -Filter '*.map' -Recurse -File)) {
    throw 'The Web build must contain index.html, JavaScript and CSS, with no source maps.'
}
Copy-Item -LiteralPath $ui -Destination (Join-Path $packageAssetsDirectory 'ui') -Recurse

Add-Type -AssemblyName System.IO.Compression.FileSystem
$dependencies = Get-Content -LiteralPath $dependencyManifest -Raw | ConvertFrom-Json
$dependencyClassJars = @(
    foreach ($artifact in $dependencies.artifacts) {
        $path = Join-Path (Split-Path -Parent $dependencyManifest) $artifact.name
        if ((Get-Item -LiteralPath $path).Length -ne $artifact.bytes -or
                (Get-FileHash -LiteralPath $path -Algorithm SHA256).Hash.ToLowerInvariant() -cne $artifact.sha256) {
            throw "Pinned dependency does not match its manifest: $($artifact.name)"
        }
        if ($artifact.name -clike '*.aar') {
            $target = Join-Path $dependenciesDirectory ([IO.Path]::GetFileNameWithoutExtension($artifact.name))
            [IO.Compression.ZipFile]::ExtractToDirectory($path, $target)
            $classesJar = Join-Path $target 'classes.jar'
            if (-not (Test-Path -LiteralPath $classesJar -PathType Leaf)) { throw "Pinned AAR has no classes.jar: $($artifact.name)" }
            $classesJar
        }
    }
)
if ($dependencyClassJars.Count -eq 0) { throw 'Pinned Shizuku class jars are missing.' }

& (Join-Path $repository 'scripts/build.ps1') -Output $nativeBuildDirectory
if ($LASTEXITCODE -ne 0) { throw 'Go native build failed.' }
$nativeInputs = [ordered]@{
    'libdevice_service.so' = (Join-Path $nativeBuildDirectory 'device-service')
    'libdevice_mcp.so' = (Join-Path $nativeBuildDirectory 'device-mcp')
}
foreach ($name in $nativeInputs.Keys) {
    $stream = [IO.File]::OpenRead($nativeInputs[$name])
    try {
        $header = [byte[]]::new(20)
        if ($stream.Read($header, 0, $header.Length) -ne $header.Length -or
                $header[0] -ne 0x7f -or $header[1] -ne 0x45 -or $header[2] -ne 0x4c -or $header[3] -ne 0x46 -or
                $header[4] -ne 2 -or $header[5] -ne 1 -or $header[18] -ne 0xb7 -or $header[19] -ne 0) {
            throw "Go payload is not a 64-bit little-endian AArch64 ELF file: $name"
        }
    } finally {
        $stream.Dispose()
    }
}
$fixedInputs = [ordered]@{
    'u2.jar' = (Join-Path $repository 'third_party/uiautomator/u2.jar')
    'applist.dex' = (Join-Path $repository 'third_party/android-applist/applist.dex')
}
foreach ($name in $fixedInputs.Keys) {
    $fixedPath = Join-Path $packageAssetsDirectory "shizuku/$name"
    Copy-Item -LiteralPath $fixedInputs[$name] -Destination $fixedPath
}
$payloads = @(
    foreach ($name in $nativeInputs.Keys) {
        $path = $nativeInputs[$name]
        [ordered]@{ name = $name; bytes = (Get-Item -LiteralPath $path).Length; sha256 = (Get-FileHash -LiteralPath $path).Hash.ToLowerInvariant() }
    }
    $pinned = Get-FixedArtifactHashes $repository
    foreach ($name in $fixedInputs.Keys) {
        $path = Join-Path $packageAssetsDirectory "shizuku/$name"
        $hash = (Get-FileHash -LiteralPath $path).Hash.ToLowerInvariant()
        if ($hash -cne $pinned[$name]) { throw "Fixed artifact differs from the Go source digest: $name" }
        [ordered]@{ name = $name; bytes = (Get-Item -LiteralPath $path).Length; sha256 = $hash }
    }
)
$embedded = [ordered]@{
    release_version = [string]$versions.release_version
    contract_version = [int]$versions.contract_version
    android_version_code = [int]$versions.android_version_code
    maintenance_evidence = [bool]$MaintenanceEvidence
    source_commit = $source.Commit
    abi = 'arm64-v8a'
    tool_catalog = $catalog
    artifacts = $payloads
}
Write-ReleaseJson (Join-Path $packageAssetsDirectory 'self-deploy/manifest.json') $embedded

# Keep the Android runtime check tied to the same Go catalog as the manifest.
$catalogJava = @"
package com.mobileuse.vnext;

final class GeneratedToolCatalog {
    static final int COUNT = $([int]$catalog.count);
    static final String SHA256 = "$($catalog.sha256)";

    private GeneratedToolCatalog() {}
}
"@
[IO.File]::WriteAllText((Join-Path $generatedDirectory 'GeneratedToolCatalog.java'), $catalogJava,
    [Text.UTF8Encoding]::new($false))

$updateBuild = @"
package com.mobileuse.vnext;
final class UpdateBuild {
    static final String SIGNING_CERT_SHA256 = "$signingFingerprint";
}
"@
[IO.File]::WriteAllText((Join-Path $generatedDirectory 'UpdateBuild.java'), $updateBuild,
    [Text.UTF8Encoding]::new($false))

$previousJavaHome = $env:JAVA_HOME
try {
    $env:JAVA_HOME = $JdkRoot
    $resources = Join-Path $workDirectory 'resources.zip'
    $baseApk = Join-Path $workDirectory 'base.apk'
    Invoke-ReleaseAndroidTool (Join-Path $buildTools 'aapt2.exe') @('compile', '--dir', (Join-Path $appDirectory 'res'), '-o', $resources)
    Invoke-ReleaseAndroidTool (Join-Path $buildTools 'aapt2.exe') @(
        'link', '-o', $baseApk, '-I', $androidJar, '-A', $packageAssetsDirectory,
        '--manifest', (Join-Path $appDirectory 'AndroidManifest.xml'), '--java', $generatedDirectory, $resources
    )
    $aidlRoot = Join-Path $appDirectory 'aidl'
    $aidlFiles = @(Get-ChildItem -LiteralPath $aidlRoot -Filter '*.aidl' -Recurse -File)
    if ($aidlFiles.Count -eq 0) { throw 'Shizuku AIDL sources are missing.' }
    # Windows aidl interprets a second positional file as output. Compile each separately.
    foreach ($aidl in $aidlFiles) {
        Invoke-ReleaseAndroidTool (Join-Path $buildTools 'aidl.exe') @(
            '-I', $aidlRoot, '-I', (Join-Path $SdkRoot "platforms/$Platform"), '-o', $generatedDirectory, $aidl.FullName
        )
    }
    $sourceFiles = @(Get-ChildItem -LiteralPath (Join-Path $appDirectory 'java'), $generatedDirectory -Filter '*.java' -Recurse -File |
        Select-Object -ExpandProperty FullName)
    $classpath = (@($androidJar, $annotationJar) + $dependencyClassJars) -join ';'
    Invoke-ReleaseAndroidTool (Join-Path $javaBin 'javac.exe') (
        @('--release', '8', '-encoding', 'UTF-8', '-classpath', $classpath, '-d', $classesDirectory) + $sourceFiles
    )
    $appClassesJar = Join-Path $workDirectory 'classes.jar'
    Invoke-ReleaseAndroidTool (Join-Path $javaBin 'jar.exe') @('--create', '--file', $appClassesJar, '--no-manifest', '-C', $classesDirectory, '.')
    Invoke-ReleaseAndroidTool (Join-Path $buildTools 'd8.bat') (
        @('--lib', $androidJar, '--min-api', '36', '--output', $dexDirectory, $appClassesJar) + $dependencyClassJars
    )

    $archive = [IO.Compression.ZipFile]::Open($baseApk, 'Update')
    try {
        # aapt2 on Windows produces asset entry names with backslashes.
        $windowsAssetEntries = @($archive.Entries | Where-Object { $_.FullName -match '^assets[/\\]' -and $_.FullName.Contains('\') })
        foreach ($entry in $windowsAssetEntries) {
            $target = $archive.CreateEntry($entry.FullName.Replace('\', '/'), [IO.Compression.CompressionLevel]::Optimal)
            $inputStream = $entry.Open()
            $outputStream = $target.Open()
            try { $inputStream.CopyTo($outputStream) } finally { $outputStream.Dispose(); $inputStream.Dispose() }
            $entry.Delete()
        }
        foreach ($dexFile in (Get-ChildItem -LiteralPath $dexDirectory -Filter '*.dex' -File)) {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
                $archive, $dexFile.FullName, $dexFile.Name, [IO.Compression.CompressionLevel]::Optimal) | Out-Null
        }
        $entryPaths = Get-EmbeddedArtifactPaths
        foreach ($name in $nativeInputs.Keys) {
            [IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
                $archive, $nativeInputs[$name], $entryPaths[$name], [IO.Compression.CompressionLevel]::NoCompression) | Out-Null
        }
    } finally {
        $archive.Dispose()
    }

    $aligned = Join-Path $workDirectory 'aligned.apk'
    $signed = Join-Path $workDirectory 'signed.apk'
    Invoke-ReleaseAndroidTool (Join-Path $buildTools 'zipalign.exe') @('-f', '-P', '16', '4', $baseApk, $aligned)
    $previousPassword = $env:MOBILE_USE_RELEASE_KEYSTORE_PASS
    try {
        [Environment]::SetEnvironmentVariable($passwordVariable, $signingPassword, 'Process')
        Invoke-ReleaseAndroidTool (Join-Path $buildTools 'apksigner.bat') @(
            'sign', '--ks', $keyFile.FullName, '--ks-type', 'PKCS12', '--ks-key-alias', $KeyAlias,
            '--ks-pass', "env:$passwordVariable", '--key-pass', "env:$passwordVariable", '--out', $signed, $aligned
        )
    } finally {
        [Environment]::SetEnvironmentVariable($passwordVariable, $previousPassword, 'Process')
        $signingPassword = $null
        $previousPassword = $null
    }
    Assert-ReleaseApk -Apk $signed -BuildTools $buildTools -Repository $repository -Expected $embedded -SigningFingerprint $signingFingerprint
    $finishedSource = Get-ReleaseSourceState $repository
    if ($finishedSource.Dirty -or $finishedSource.Commit -cne $source.Commit) {
        throw 'Source changed during the formally signed APK build.'
    }
    [IO.File]::Move($signed, $apk)
    Write-Output "Control APK: $apk ($((Get-Item -LiteralPath $apk).Length) bytes, release=$($versions.release_version), vc=$($versions.android_version_code))"
} finally {
    $env:JAVA_HOME = $previousJavaHome
}
