param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0',
    [string]$BuildToolsVersion = '36.0.0'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Build pipeline: pnpm/Vite SPA into build/web-assets/ui, then native SDK
# aapt2 -> javac -> d8 -> zipalign -> apksigner. The installed API 37 platform
# supplies compile stubs; manifest and dex target API 36.
function Invoke-AndroidTool {
    param([string]$Executable, [string[]]$ToolArguments)
    & $Executable @ToolArguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable exited with code $LASTEXITCODE"
    }
}

$appDirectory = Join-Path $PSScriptRoot 'app/src/main'
$webDirectory = Join-Path $PSScriptRoot 'web'
$buildDirectory = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'build'))
$workDirectory = [System.IO.Path]::GetFullPath((Join-Path $buildDirectory 'work'))
$webAssetsDirectory = [System.IO.Path]::GetFullPath((Join-Path $buildDirectory 'web-assets'))
$signingDirectory = Join-Path $buildDirectory 'signing'
$classesDirectory = Join-Path $workDirectory 'classes'
$generatedDirectory = Join-Path $workDirectory 'generated'
$dexDirectory = Join-Path $workDirectory 'dex'
$androidJar = Join-Path $SdkRoot "platforms/$Platform/android.jar"
$buildTools = Join-Path $SdkRoot "build-tools/$BuildToolsVersion"
$javaBin = Join-Path $JdkRoot 'bin'
$apk = Join-Path $buildDirectory 'control.apk'

foreach ($required in @($androidJar, (Join-Path $javaBin 'javac.exe'),
        (Join-Path $javaBin 'jar.exe'), (Join-Path $javaBin 'keytool.exe'),
        (Join-Path $buildTools 'aapt2.exe'), (Join-Path $buildTools 'd8.bat'),
        (Join-Path $buildTools 'zipalign.exe'), (Join-Path $buildTools 'apksigner.bat'))) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required SDK/JDK file is missing: $required"
    }
}

# The APK bundles the SPA, so the front-end toolchain is part of the build prerequisites.
$nodeCommand = Get-Command node -ErrorAction SilentlyContinue
$pnpmCommand = Get-Command pnpm -ErrorAction SilentlyContinue
if ($null -eq $nodeCommand -or $null -eq $pnpmCommand) {
    throw "前端构建需要 Node 24 与 pnpm 11，但当前主机未找到 node 或 pnpm。请安装 Node 24 / pnpm 11 并确保其可在 PATH 中解析。"
}

# Clean only this project's resolved build/work; retain signing identity across rebuilds.
$projectDirectory = [System.IO.Path]::GetFullPath($PSScriptRoot)
if ((Split-Path -Parent $buildDirectory) -ne $projectDirectory -or
        (Split-Path -Parent $workDirectory) -ne $buildDirectory -or
        (Split-Path -Parent $webAssetsDirectory) -ne $buildDirectory) {
    throw "Refusing to clean an output path outside android-control/build: $workDirectory or $webAssetsDirectory"
}
if (Test-Path -LiteralPath $workDirectory) {
    Remove-Item -LiteralPath $workDirectory -Recurse -Force
}
# Always rebuild the bundled SPA from scratch so stale content-hashed assets
# cannot survive into the APK.
if (Test-Path -LiteralPath $webAssetsDirectory) {
    Remove-Item -LiteralPath $webAssetsDirectory -Recurse -Force
}
# A failed build must not leave an older final APK looking like a new successful build.
if (Test-Path -LiteralPath $apk) {
    Remove-Item -LiteralPath $apk -Force
}
New-Item -ItemType Directory -Path $classesDirectory, $generatedDirectory,
    $dexDirectory, $signingDirectory, $webAssetsDirectory -Force | Out-Null

# Build the SPA into build/web-assets/ui (Vite outDir). It stays inside the
# ignored android-control/build tree and never touches app/src/main/assets.
& pnpm --dir $webDirectory install --frozen-lockfile
if ($LASTEXITCODE -ne 0) {
    throw "pnpm install --frozen-lockfile failed with exit code $LASTEXITCODE"
}
& pnpm --dir $webDirectory build
if ($LASTEXITCODE -ne 0) {
    throw "pnpm build failed with exit code $LASTEXITCODE"
}

$webIndex = Join-Path $webAssetsDirectory 'ui/index.html'
if (-not (Test-Path -LiteralPath $webIndex -PathType Leaf)) {
    throw "Front-end build did not produce: $webIndex"
}
$sourceMaps = @(Get-ChildItem -LiteralPath $webAssetsDirectory -Filter '*.map' -Recurse -File)
if ($sourceMaps.Count -gt 0) {
    throw "Front-end build produced $($sourceMaps.Count) source map file(s) under $webAssetsDirectory; source maps must not be bundled."
}
$uiAssetsDirectory = Join-Path $webAssetsDirectory 'ui/assets'
$scriptAssets = @(Get-ChildItem -LiteralPath $uiAssetsDirectory -Filter '*.js' -File -ErrorAction SilentlyContinue)
$styleAssets = @(Get-ChildItem -LiteralPath $uiAssetsDirectory -Filter '*.css' -File -ErrorAction SilentlyContinue)
if ($scriptAssets.Count -eq 0 -or $styleAssets.Count -eq 0) {
    throw "Front-end build must contain at least one assets/*.js and one assets/*.css under: $uiAssetsDirectory"
}

$previousJavaHome = $env:JAVA_HOME
try {
    $env:JAVA_HOME = $JdkRoot
    $resources = Join-Path $workDirectory 'resources.zip'
    Invoke-AndroidTool (Join-Path $buildTools 'aapt2.exe') @(
        'compile', '--dir', (Join-Path $appDirectory 'res'), '-o', $resources
    )
    $baseApk = Join-Path $workDirectory 'base.apk'
    Invoke-AndroidTool (Join-Path $buildTools 'aapt2.exe') @(
        'link', '-o', $baseApk, '-I', $androidJar, '-A', $webAssetsDirectory,
        '--manifest', (Join-Path $appDirectory 'AndroidManifest.xml'),
        '--java', $generatedDirectory, $resources
    )
    # aapt2 2.20 on Windows writes -A asset entries with native backslashes
    # (assets/ui\index.html); AssetManager.open("ui/index.html") looks up the exact
    # ZIP entry "assets/ui/index.html", so normalize separators to the ZIP '/'.
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $baseArchive = [System.IO.Compression.ZipFile]::Open($baseApk, 'Update')
    try {
        $windowsAssetEntries = @($baseArchive.Entries | Where-Object {
            ($_.FullName.StartsWith('assets/') -or $_.FullName.StartsWith('assets\')) -and
                $_.FullName.Contains('\')
        })
        foreach ($entry in $windowsAssetEntries) {
            $targetName = $entry.FullName.Replace('\', '/')
            $sourceStream = $entry.Open()
            try {
                $targetEntry = $baseArchive.CreateEntry(
                    $targetName, [System.IO.Compression.CompressionLevel]::Optimal
                )
                $targetStream = $targetEntry.Open()
                try {
                    $sourceStream.CopyTo($targetStream)
                } finally {
                    $targetStream.Dispose()
                }
            } finally {
                $sourceStream.Dispose()
            }
            $entry.Delete()
        }
        if ($null -eq $baseArchive.GetEntry('assets/ui/index.html')) {
            throw "aapt2 link did not package assets/ui/index.html into the APK"
        }
    } finally {
        $baseArchive.Dispose()
    }
    $sourceFiles = @(Get-ChildItem -LiteralPath (Join-Path $appDirectory 'java'),
        $generatedDirectory -Filter '*.java' -Recurse | Select-Object -ExpandProperty FullName)
    Invoke-AndroidTool (Join-Path $javaBin 'javac.exe') (
        @('--release', '8', '-encoding', 'UTF-8', '-classpath', $androidJar,
            '-d', $classesDirectory) + $sourceFiles
    )
    $classesJar = Join-Path $workDirectory 'classes.jar'
    Invoke-AndroidTool (Join-Path $javaBin 'jar.exe') @(
        '--create', '--file', $classesJar, '--no-manifest', '-C', $classesDirectory, '.'
    )
    Invoke-AndroidTool (Join-Path $buildTools 'd8.bat') @(
        '--lib', $androidJar, '--min-api', '36', '--output', $dexDirectory, $classesJar
    )
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::Open($baseApk, 'Update')
    try {
        [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
            $archive, (Join-Path $dexDirectory 'classes.dex'), 'classes.dex'
        ) | Out-Null
    } finally {
        $archive.Dispose()
    }
    $alignedApk = Join-Path $workDirectory 'aligned.apk'
    Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @('-f', '4', $baseApk, $alignedApk)

    # Development signing only. Keeping this ignored keystore allows adb install -r.
    $keystore = Join-Path $signingDirectory 'debug.keystore'
    if (-not (Test-Path -LiteralPath $keystore)) {
        Invoke-AndroidTool (Join-Path $javaBin 'keytool.exe') @(
            '-genkeypair', '-keystore', $keystore, '-alias', 'control-debug',
            '-storepass', 'android', '-keypass', 'android', '-keyalg', 'RSA',
            '-keysize', '2048', '-validity', '3650', '-dname', 'CN=Mobile Use Control Development'
        )
    }
    Invoke-AndroidTool (Join-Path $buildTools 'apksigner.bat') @(
        'sign', '--ks', $keystore, '--ks-key-alias', 'control-debug',
        '--ks-pass', 'pass:android', '--key-pass', 'pass:android', '--out', $apk, $alignedApk
    )
    Invoke-AndroidTool (Join-Path $buildTools 'apksigner.bat') @('verify', '--verbose', $apk)
    Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @('-c', '4', $apk)
    $apkBytes = (Get-Item -LiteralPath $apk).Length
    if ($apkBytes -ge 524288) {
        throw "Control APK is $apkBytes bytes, at or above the 524288-byte (512 KiB) hard limit."
    }
    $webAssetFileCount = @(Get-ChildItem -LiteralPath $webAssetsDirectory -Recurse -File).Count
    Write-Output "Control APK: $apk"
    Write-Output "Control APK size: $apkBytes bytes; front-end artifacts: $webAssetFileCount files"
} finally {
    $env:JAVA_HOME = $previousJavaHome
}
