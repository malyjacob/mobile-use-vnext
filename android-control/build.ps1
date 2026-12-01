param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0',
    [string]$BuildToolsVersion = '36.0.0',
    [switch]$ShizukuDevelopment,
    [string]$DeviceService = ''
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Build pipeline: pnpm/Vite SPA into build/web-assets/ui, then native SDK
# aapt2 -> javac -> d8 -> zipalign -> apksigner. The installed API 37 platform
# supplies compile stubs; manifest and dex target API 36.
#
# The default build produces android-control/build/control.apk and keeps the
# original 512 KiB assertion. The explicit -ShizukuDevelopment switch instead
# produces the development-only android-control/build/control-shizuku.apk:
# same package and control signing identity, plus the pinned Shizuku API and
# AIDL, the Java sources under shizuku/src/main, the same-source Linux arm64 Go
# device-service as a STORED 16 KiB-aligned lib/arm64-v8a entry, and the pinned
# uiautomator JAR at assets/shizuku/u2.jar. That development artifact is not a
# release product and has no 512 KiB limit.
function Invoke-AndroidTool {
    param([string]$Executable, [string[]]$ToolArguments)
    & $Executable @ToolArguments
    if ($LASTEXITCODE -ne 0) {
        throw "$Executable exited with code $LASTEXITCODE"
    }
}

function Get-ZipEntrySha256 {
    param($Entry)
    $sha = [System.Security.Cryptography.SHA256]::Create()
    $stream = $Entry.Open()
    try {
        $bytes = $sha.ComputeHash($stream)
    } finally {
        $stream.Dispose()
        $sha.Dispose()
    }
    return [System.BitConverter]::ToString($bytes).Replace('-', '').ToLowerInvariant()
}

$appDirectory = Join-Path $PSScriptRoot 'app/src/main'
$shizukuDirectory = Join-Path $PSScriptRoot 'shizuku'
$shizukuSourceDirectory = Join-Path $shizukuDirectory 'src/main'
$repository = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$webDirectory = Join-Path $PSScriptRoot 'web'
$buildDirectory = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'build'))
$workDirectory = [System.IO.Path]::GetFullPath((Join-Path $buildDirectory 'work'))
$webAssetsDirectory = [System.IO.Path]::GetFullPath((Join-Path $buildDirectory 'web-assets'))
$packageAssetsDirectory = Join-Path $workDirectory 'assets'
$dependenciesDirectory = Join-Path $workDirectory 'dependencies'
$nativeBuildDirectory = Join-Path $workDirectory 'native'
$packagedLibraryDirectory = Join-Path $workDirectory 'apk/lib/arm64-v8a'
$signingDirectory = Join-Path $buildDirectory 'signing'
$classesDirectory = Join-Path $workDirectory 'classes'
$generatedDirectory = Join-Path $workDirectory 'generated'
$dexDirectory = Join-Path $workDirectory 'dex'
$androidJar = Join-Path $SdkRoot "platforms/$Platform/android.jar"
$buildTools = Join-Path $SdkRoot "build-tools/$BuildToolsVersion"
$javaBin = Join-Path $JdkRoot 'bin'
$manifest = if ($ShizukuDevelopment) {
    Join-Path $shizukuSourceDirectory 'AndroidManifest.xml'
} else {
    Join-Path $appDirectory 'AndroidManifest.xml'
}
$apk = Join-Path $buildDirectory $(if ($ShizukuDevelopment) { 'control-shizuku.apk' } else { 'control.apk' })

foreach ($required in @($androidJar, (Join-Path $javaBin 'javac.exe'),
        (Join-Path $javaBin 'jar.exe'), (Join-Path $javaBin 'keytool.exe'),
        (Join-Path $buildTools 'aapt2.exe'), (Join-Path $buildTools 'd8.bat'),
        (Join-Path $buildTools 'zipalign.exe'), (Join-Path $buildTools 'apksigner.bat'))) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required SDK/JDK file is missing: $required"
    }
}

$dependencyManifest = Join-Path $repository 'third_party/shizuku-api/13.1.5/manifest.json'
$annotationJar = Join-Path $repository 'third_party/shizuku-api/13.1.5/annotation-1.3.0.jar'
$u2JarSource = Join-Path $repository 'third_party/uiautomator/u2.jar'
$appListDexSource = Join-Path $repository 'third_party/android-applist/applist.dex'
$deviceGoSource = Join-Path $repository 'internal/android/device.go'
$appListGoSource = Join-Path $repository 'internal/android/applist.go'
$dependencyClassJars = @()
$u2Sha256 = ''
$appListSha256 = ''

if ($ShizukuDevelopment) {
    foreach ($required in @(
            $manifest,
            (Join-Path $shizukuSourceDirectory 'java'),
            (Join-Path $shizukuSourceDirectory 'aidl'),
            $dependencyManifest,
            $annotationJar,
            $u2JarSource,
            $appListDexSource,
            $deviceGoSource,
            $appListGoSource,
            (Join-Path $buildTools 'aidl.exe'),
            (Join-Path $SdkRoot "platforms/$Platform/framework.aidl"))) {
        if (-not (Test-Path -LiteralPath $required)) {
            throw "Required development build input is missing: $required"
        }
    }
    # The pinned artifact hashes are owned by internal/android/device.go and applist.go;
    # use the same constants here instead of maintaining second hand-copied values.
    $deviceGoText = [System.IO.File]::ReadAllText($deviceGoSource)
    if ($deviceGoText -match 'U2JarSHA256\s*=\s*"([0-9a-f]{64})"') {
        $u2Sha256 = $Matches[1]
    } else {
        throw "internal/android/device.go does not declare U2JarSHA256"
    }
    $u2SourceHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $u2JarSource).Hash.ToLowerInvariant()
    if ($u2SourceHash -ne $u2Sha256) {
        throw "third_party/uiautomator/u2.jar does not match the pinned U2JarSHA256: $u2SourceHash"
    }
    $appListGoText = [System.IO.File]::ReadAllText($appListGoSource)
    if ($appListGoText -match 'AppListDexSHA256\s*=\s*"([0-9a-f]{64})"') {
        $appListSha256 = $Matches[1]
    } else {
        throw "internal/android/applist.go does not declare AppListDexSHA256"
    }
    $appListSourceHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $appListDexSource).Hash.ToLowerInvariant()
    if ($appListSourceHash -ne $appListSha256) {
        throw "third_party/android-applist/applist.dex does not match the pinned AppListDexSHA256: $appListSourceHash"
    }
    $versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
    $releaseVersion = [string]$versions.release_version
    $androidVersionCode = [string]$versions.android_version_code
    if ($releaseVersion -notmatch '^\d+\.\d+\.\d+$') {
        throw "release/versions.json release_version is invalid: $releaseVersion"
    }
    if ($androidVersionCode -notmatch '^[1-9][0-9]{0,8}$') {
        throw "release/versions.json android_version_code is invalid: $androidVersionCode"
    }
    # The generated version files must be current before a development build
    # that may not invoke scripts/build.ps1 (and therefore may not regenerate).
    & (Join-Path $repository 'scripts/generate-version.ps1') -Check
    if ($LASTEXITCODE -ne 0) {
        throw "Generated version files are stale; run scripts/generate-version.ps1 first."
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
if ($ShizukuDevelopment) {
    New-Item -ItemType Directory -Path $dependenciesDirectory, $packageAssetsDirectory,
        $packagedLibraryDirectory -Force | Out-Null
}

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

    $assetsInput = $webAssetsDirectory
    $deviceServiceHash = ''
    if ($ShizukuDevelopment) {
        # ------------------------------------------------------------ pinned API
        $dependencies = Get-Content -LiteralPath $dependencyManifest -Raw | ConvertFrom-Json
        $dependencyDirectory = Split-Path -Parent $dependencyManifest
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
                Add-Type -AssemblyName System.IO.Compression.FileSystem
                $destination = Join-Path $dependenciesDirectory `
                    ([System.IO.Path]::GetFileNameWithoutExtension([string]$artifact.name))
                [System.IO.Compression.ZipFile]::ExtractToDirectory($path, $destination)
                $classesJar = Join-Path $destination 'classes.jar'
                if (-not (Test-Path -LiteralPath $classesJar -PathType Leaf)) {
                    throw "Pinned AAR has no classes.jar: $path"
                }
                $dependencyClassJars += $classesJar
            }
        }
        if ($dependencyClassJars.Count -eq 0) {
            throw "No pinned Shizuku AAR produced a classes.jar."
        }

        # ------------------------------------------------------- Go device-service
        $sourceDeviceService = ''
        if ($DeviceService -ne '') {
            $sourceDeviceService = if ([System.IO.Path]::IsPathRooted($DeviceService)) {
                [System.IO.Path]::GetFullPath($DeviceService)
            } else {
                [System.IO.Path]::GetFullPath((Join-Path $repository $DeviceService))
            }
            if (-not (Test-Path -LiteralPath $sourceDeviceService -PathType Leaf)) {
                throw "Explicit device-service artifact is missing: $sourceDeviceService"
            }
        } else {
            New-Item -ItemType Directory -Path $nativeBuildDirectory -Force | Out-Null
            & (Join-Path $repository 'scripts/build.ps1') -Output $nativeBuildDirectory
            if ($LASTEXITCODE -ne 0) {
                throw "scripts/build.ps1 failed with exit code $LASTEXITCODE"
            }
            $sourceDeviceService = Join-Path $nativeBuildDirectory 'device-service'
            if (-not (Test-Path -LiteralPath $sourceDeviceService -PathType Leaf)) {
                throw "scripts/build.ps1 did not produce device-service: $sourceDeviceService"
            }
        }
        $packagedDeviceService = Join-Path $packagedLibraryDirectory 'libdevice_service.so'
        Copy-Item -LiteralPath $sourceDeviceService -Destination $packagedDeviceService -Force
        $elf = [System.IO.File]::ReadAllBytes($packagedDeviceService)
        if ($elf.Length -lt 20 -or $elf[0] -ne 0x7F -or $elf[1] -ne 0x45 -or
                $elf[2] -ne 0x4C -or $elf[3] -ne 0x46) {
            throw "device-service artifact is not an ELF file: $sourceDeviceService"
        }
        $machine = [int]$elf[18] -bor ([int]$elf[19] -shl 8)
        if ($machine -ne 0xB7) {
            throw "device-service artifact is not AArch64: $sourceDeviceService"
        }
        $deviceServiceHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $packagedDeviceService).Hash.ToLowerInvariant()
        Write-Output ("Device-service ELF: {0} bytes={1} sha256={2}" -f
            $packagedDeviceService, $elf.Length, $deviceServiceHash)

        # ------------------------------------------------------------ APK assets
        New-Item -ItemType Directory -Path (Join-Path $packageAssetsDirectory 'shizuku') -Force | Out-Null
        Copy-Item -LiteralPath (Join-Path $webAssetsDirectory 'ui') `
            -Destination (Join-Path $packageAssetsDirectory 'ui') -Recurse -Force
        Copy-Item -LiteralPath $u2JarSource `
            -Destination (Join-Path $packageAssetsDirectory 'shizuku/u2.jar') -Force
        if ($null -eq (Get-Item -LiteralPath (Join-Path $packageAssetsDirectory 'shizuku/u2.jar'))) {
            throw "Development asset staging did not produce assets/shizuku/u2.jar"
        }
        Copy-Item -LiteralPath $appListDexSource `
            -Destination (Join-Path $packageAssetsDirectory 'shizuku/applist.dex') -Force
        if ($null -eq (Get-Item -LiteralPath (Join-Path $packageAssetsDirectory 'shizuku/applist.dex'))) {
            throw "Development asset staging did not produce assets/shizuku/applist.dex"
        }
        $assetsInput = $packageAssetsDirectory
    }

    $resources = Join-Path $workDirectory 'resources.zip'
    Invoke-AndroidTool (Join-Path $buildTools 'aapt2.exe') @(
        'compile', '--dir', (Join-Path $appDirectory 'res'), '-o', $resources
    )
    $baseApk = Join-Path $workDirectory 'base.apk'
    if ($ShizukuDevelopment) {
        Invoke-AndroidTool (Join-Path $buildTools 'aapt2.exe') @(
            'link', '-o', $baseApk, '-I', $androidJar, '-A', $assetsInput,
            '--manifest', $manifest, '--java', $generatedDirectory,
            '--version-code', $androidVersionCode, '--version-name', $releaseVersion,
            $resources
        )
    } else {
        Invoke-AndroidTool (Join-Path $buildTools 'aapt2.exe') @(
            'link', '-o', $baseApk, '-I', $androidJar, '-A', $assetsInput,
            '--manifest', $manifest,
            '--java', $generatedDirectory, $resources
        )
    }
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

    if ($ShizukuDevelopment) {
        # ------------------------------------------------------------ AIDL sources
        $aidlRoot = Join-Path $shizukuSourceDirectory 'aidl'
        $aidlFiles = @(Get-ChildItem -LiteralPath $aidlRoot -Filter '*.aidl' -Recurse -File)
        if ($aidlFiles.Count -eq 0) {
            throw "Development AIDL sources are missing under: $aidlRoot"
        }
        # aidl.exe accepts one INPUT plus an optional positional OUTPUT; passing
        # several AIDL files in one invocation makes it treat the last one as
        # OUTPUT (build-tools 36.0.0), overwriting a source file. Generate each
        # contract in its own invocation against the shared output directory.
        foreach ($aidlFile in $aidlFiles) {
            Invoke-AndroidTool (Join-Path $buildTools 'aidl.exe') @(
                '-I', $aidlRoot, '-I', (Join-Path $SdkRoot "platforms/$Platform"),
                '-o', $generatedDirectory, $aidlFile.FullName
            )
        }
    }

    $sourceFiles = @(Get-ChildItem -LiteralPath (Join-Path $appDirectory 'java'),
        $generatedDirectory -Filter '*.java' -Recurse | Select-Object -ExpandProperty FullName)
    if ($ShizukuDevelopment) {
        $shizukuSources = @(Get-ChildItem -LiteralPath (Join-Path $shizukuSourceDirectory 'java') `
            -Filter '*.java' -Recurse -File | Select-Object -ExpandProperty FullName)
        if ($shizukuSources.Count -eq 0) {
            throw "Development Java sources are missing under: $shizukuSourceDirectory/java"
        }
        $sourceFiles = @($sourceFiles + $shizukuSources)
    }
    if ($ShizukuDevelopment) {
        $classpath = (@($androidJar, $annotationJar) + $dependencyClassJars) -join ';'
    } else {
        $classpath = $androidJar
    }
    Invoke-AndroidTool (Join-Path $javaBin 'javac.exe') (
        @('--release', '8', '-encoding', 'UTF-8', '-classpath', $classpath,
            '-d', $classesDirectory) + $sourceFiles
    )
    $classesJar = Join-Path $workDirectory 'classes.jar'
    Invoke-AndroidTool (Join-Path $javaBin 'jar.exe') @(
        '--create', '--file', $classesJar, '--no-manifest', '-C', $classesDirectory, '.'
    )
    $dexInputs = @($classesJar)
    if ($ShizukuDevelopment) {
        $dexInputs += $dependencyClassJars
    }
    Invoke-AndroidTool (Join-Path $buildTools 'd8.bat') (
        @('--lib', $androidJar, '--min-api', '36', '--output', $dexDirectory) + $dexInputs
    )
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    $archive = [System.IO.Compression.ZipFile]::Open($baseApk, 'Update')
    try {
        foreach ($dexFile in (Get-ChildItem -LiteralPath $dexDirectory -Filter '*.dex' -File)) {
            [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
                $archive, $dexFile.FullName, $dexFile.Name,
                [System.IO.Compression.CompressionLevel]::Optimal
            ) | Out-Null
        }
        if ($null -eq $archive.GetEntry('classes.dex')) {
            throw "d8 did not produce classes.dex"
        }
        if ($ShizukuDevelopment) {
            [System.IO.Compression.ZipFileExtensions]::CreateEntryFromFile(
                $archive, $packagedDeviceService, 'lib/arm64-v8a/libdevice_service.so',
                [System.IO.Compression.CompressionLevel]::NoCompression
            ) | Out-Null
        }
    } finally {
        $archive.Dispose()
    }
    $alignedApk = Join-Path $workDirectory 'aligned.apk'
    if ($ShizukuDevelopment) {
        Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @(
            '-f', '-P', '16', '4', $baseApk, $alignedApk
        )
    } else {
        Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @('-f', '4', $baseApk, $alignedApk)
    }

    # Development signing only. Keeping this ignored keystore allows adb install -r.
    # The Shizuku development APK reuses the control identity so it can replace the
    # installed control APK and reach the same private app data.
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
    if ($ShizukuDevelopment) {
        Invoke-AndroidTool (Join-Path $buildTools 'apksigner.bat') @(
            'verify', '--verbose', '--print-certs', $apk
        )
        Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @(
            '-c', '-P', '16', '-v', '4', $apk
        )
    } else {
        Invoke-AndroidTool (Join-Path $buildTools 'apksigner.bat') @('verify', '--verbose', $apk)
        Invoke-AndroidTool (Join-Path $buildTools 'zipalign.exe') @('-c', '4', $apk)
    }

    $apkBytes = (Get-Item -LiteralPath $apk).Length
    if ($ShizukuDevelopment) {
        # ------------------------------------------------------ development APK checks
        Add-Type -AssemblyName System.IO.Compression.FileSystem
        $checkArchive = [System.IO.Compression.ZipFile]::OpenRead($apk)
        try {
            $libraries = @($checkArchive.Entries | Where-Object { $_.FullName -like 'lib/*/*.so' })
            if ($libraries.Count -ne 1) {
                throw "Development APK must carry exactly one native entry; found $($libraries.Count)."
            }
            $library = $libraries[0]
            if ($library.FullName -ne 'lib/arm64-v8a/libdevice_service.so') {
                throw "Development APK native entry is unexpected: $($library.FullName)"
            }
            if ($library.CompressedLength -ne $library.Length) {
                throw "Development APK native entry is not STORED: $($library.FullName)"
            }
            foreach ($asset in @('classes.dex', 'assets/ui/index.html', 'assets/shizuku/u2.jar', 'assets/shizuku/applist.dex')) {
                if ($null -eq $checkArchive.GetEntry($asset)) {
                    throw "Development APK is missing: $asset"
                }
            }
            $u2Entry = $checkArchive.GetEntry('assets/shizuku/u2.jar')
            $u2PackagedHash = Get-ZipEntrySha256 $u2Entry
            if ($u2PackagedHash -ne $u2Sha256) {
                throw "Packaged assets/shizuku/u2.jar does not match the pinned U2JarSHA256: $u2PackagedHash"
            }
            $appListEntry = $checkArchive.GetEntry('assets/shizuku/applist.dex')
            $appListPackagedHash = Get-ZipEntrySha256 $appListEntry
            if ($appListPackagedHash -ne $appListSha256) {
                throw "Packaged assets/shizuku/applist.dex does not match the pinned AppListDexSHA256: $appListPackagedHash"
            }
            $libraryEntry = $checkArchive.GetEntry('lib/arm64-v8a/libdevice_service.so')
            $libraryPackagedHash = Get-ZipEntrySha256 $libraryEntry
            if ($libraryPackagedHash -ne $deviceServiceHash) {
                throw "Packaged libdevice_service.so does not match the build input: $libraryPackagedHash"
            }
        } finally {
            $checkArchive.Dispose()
        }

        $badging = (& (Join-Path $buildTools 'aapt2.exe') dump badging $apk) -join "`n"
        if ($LASTEXITCODE -ne 0) {
            throw 'aapt2 dump badging failed.'
        }
        if ($badging -notmatch "package: name='com.mobileuse.vnext'") {
            throw 'Development APK package name is unexpected.'
        }
        if ($badging -notmatch ("versionCode='" + [regex]::Escape($androidVersionCode) + "'")) {
            throw "Development APK versionCode is not $androidVersionCode."
        }
        if ($badging -notmatch "native-code: 'arm64-v8a'") {
            throw 'Development APK does not declare the arm64-v8a native code.'
        }
        $xmltree = (& (Join-Path $buildTools 'aapt2.exe') dump xmltree --file AndroidManifest.xml $apk) -join "`n"
        if ($LASTEXITCODE -ne 0) {
            throw 'aapt2 dump xmltree failed.'
        }
        if ($xmltree -notmatch 'extractNativeLibs\(0x[0-9a-f]+\)=true') {
            throw 'Development APK does not set android:extractNativeLibs="true".'
        }
        if ($xmltree -notmatch 'debuggable\(0x[0-9a-f]+\)=true') {
            throw 'Development APK is not debuggable; run-as configuration deployment would fail.'
        }
        foreach ($requiredAttribute in @(
                'rikka.shizuku.ShizukuProvider',
                'com.mobileuse.vnext.shizuku',
                'moe.shizuku.manager.permission.API_V23',
                'moe.shizuku.client.V3_SUPPORT')) {
            if ($xmltree -notmatch [regex]::Escape($requiredAttribute)) {
                throw "Development APK manifest is missing the self-written attribute: $requiredAttribute"
            }
        }
        $webAssetFileCount = @(Get-ChildItem -LiteralPath $webAssetsDirectory -Recurse -File).Count
        $apkHash = (Get-FileHash -Algorithm SHA256 -LiteralPath $apk).Hash.ToLowerInvariant()
        Write-Output "Shizuku development APK: $apk"
        Write-Output ("Shizuku development APK size: {0} bytes (no 512 KiB assertion); front-end artifacts: {1} files" -f
            $apkBytes, $webAssetFileCount)
        Write-Output "Shizuku development APK sha256: $apkHash"
        Write-Output ("Shizuku development APK version: {0} versionCode={1}; u2.jar sha256={2}; applist.dex sha256={3}; device-service sha256={4}" -f
            $releaseVersion, $androidVersionCode, $u2Sha256, $appListSha256, $deviceServiceHash)
    } else {
        if ($apkBytes -ge 524288) {
            throw "Control APK is $apkBytes bytes, at or above the 524288-byte (512 KiB) hard limit."
        }
        $webAssetFileCount = @(Get-ChildItem -LiteralPath $webAssetsDirectory -Recurse -File).Count
        Write-Output "Control APK: $apk"
        Write-Output "Control APK size: $apkBytes bytes; front-end artifacts: $webAssetFileCount files"
    }
} finally {
    $env:JAVA_HOME = $previousJavaHome
}
