# Run after the normal Android build has prepared the pinned dependencies and AIDL stubs.
# Only for testing. No production signing inputs or device-service binaries are used.
param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0',
    [string]$BuildToolsVersion = '36.0.0'
)
$ErrorActionPreference='Stop'
Set-StrictMode -Version Latest
$android = (Resolve-Path "$PSScriptRoot/../..").Path
$repo = (Resolve-Path "$android/..").Path
. "$repo/scripts/release-apk.ps1"
$work = Join-Path "$android/build" ('update-test-' + [guid]::NewGuid().ToString('N'))
$package = 'com.mobileuse.vnext.updatetest'
$tools = "$SdkRoot/build-tools/$BuildToolsVersion"
$jar = "$SdkRoot/platforms/$Platform/android.jar"
$bin = "$JdkRoot/bin"
$base = "$android/app/src/main"
$generated = "$android/build/work/generated"
$jars = @(Get-ChildItem "$android/build/work/dependencies" -File -Recurse -Filter 'classes.jar' | Select-Object -ExpandProperty FullName)
if ($jars.Count -ne 4) { throw 'Run the normal Android build to prepare its four dependencies first.' }
$versions = Get-Content -Raw "$repo/release/versions.json" | ConvertFrom-Json
$previous = (git -C $repo show ($versions.source_commit + ':release/versions.json')) -join [Environment]::NewLine | ConvertFrom-Json
if ($previous.android_version_code -ge $versions.android_version_code) { throw 'Need increasing test versions.' }
$commit = git -C $repo rev-parse HEAD
$catalog = Get-ReleaseCatalog $repo
$keyDir = Join-Path ([IO.Path]::GetTempPath()) 'mobile-use-isolated-updater'
New-Item -ItemType Directory -Force -Path $keyDir, $work | Out-Null
$passFile = "$keyDir/key.dpapi"
if (!(Test-Path -LiteralPath $passFile)) {
    $plain = [guid]::NewGuid().ToString('N')
    ConvertTo-SecureString -AsPlainText -Force $plain | ConvertFrom-SecureString | Set-Content -Encoding ASCII $passFile
}
$secret = Get-Content $passFile | ConvertTo-SecureString
$env:MOBILE_USE_FIXTURE_KEYPASS = [Net.NetworkCredential]::new('', $secret).Password
$oldHome = $env:JAVA_HOME
$env:JAVA_HOME=$JdkRoot
$encoding = [Text.UTF8Encoding]::new($false)
$artifacts = "$work/artifacts"
function New-IsolatedKey([string]$Name) {
    if (!(Test-Path "$keyDir/$Name.p12")) {
        Invoke-ReleaseAndroidTool "$bin/keytool.exe" @('-genkeypair','-keystore',"$keyDir/$Name.p12",'-storetype','PKCS12',
            '-storepass:env','MOBILE_USE_FIXTURE_KEYPASS','-alias','fixture','-keyalg','RSA','-keysize','2048',
            '-validity','3650','-dname','CN=Isolated Update Fixture','-noprompt')
    }
}
function Write-IsolatedApk([string]$Name, [string]$Key, [string]$Aligned) {
    Invoke-ReleaseAndroidTool "$tools/apksigner.bat" @('sign','--ks',"$keyDir/$Key.p12",'--ks-type','PKCS12',
        '--ks-key-alias','fixture','--ks-pass','env:MOBILE_USE_FIXTURE_KEYPASS','--out',$Name,$Aligned)
    Invoke-ReleaseAndroidTool "$tools/apksigner.bat" @('verify',$Name)
}
function New-IsolatedBuild([string]$Name, $Version) {
    $stage = "$work/$Name"
    New-Item -ItemType Directory -Force -Path "$stage/classes","$stage/gen","$stage/dex","$stage/assets/self-deploy" | Out-Null
    Copy-Item -Recurse "$work/ui" "$stage/assets/ui"
    if ($Name -eq 'older') {
        foreach ($variant in @('good','bad')) { Copy-Item -Recurse "$artifacts/$variant" "$stage/assets/$variant" }
    }
    Write-ReleaseJson "$stage/assets/self-deploy/manifest.json" ([ordered]@{
        release_version=$Version.release_version; contract_version=$versions.contract_version
        android_version_code=$Version.android_version_code; maintenance_evidence=$false
        source_commit=$commit; abi='arm64-v8a'; tool_catalog=$catalog
    })
    $manifest = [IO.File]::ReadAllText("$base/AndroidManifest.xml") -replace '(?s)<provider\s+.*?/>',''
    $manifest = $manifest.Replace('android:debuggable="false"','android:debuggable="true"').Replace('@string/app_name','Update Fixture')
    $manifest = $manifest -replace 'android:versionCode="\d+"',('android:versionCode="'+$Version.android_version_code+'"')
    $manifest = $manifest.Replace('@string/app_version',$Version.release_version)
    [IO.File]::WriteAllText("$stage/AndroidManifest.xml",$manifest,$encoding)
    Invoke-ReleaseAndroidTool "$tools/aapt2.exe" @('link','-o',"$stage/base.apk",'-I',$jar,'-A',"$stage/assets",
        '--manifest',"$stage/AndroidManifest.xml",'--rename-manifest-package',$package,'--java',"$stage/gen","$work/res.zip")
    # Exercise the candidate synchronization protocol on both sides of the test upgrade.
    $javaVersion = [IO.File]::ReadAllText("$base/java/com/mobileuse/vnext/GeneratedVersion.java")
    $javaVersion = $javaVersion.Replace($versions.release_version,$Version.release_version)
    $javaVersion = $javaVersion -replace 'ANDROID_VERSION_CODE = \d+',('ANDROID_VERSION_CODE = '+$Version.android_version_code)
    [IO.File]::WriteAllText("$stage/gen/GeneratedVersion.java",$javaVersion,$encoding)
    [IO.File]::WriteAllText("$stage/gen/UpdateBuild.java",
        ('package com.mobileuse.vnext; final class UpdateBuild { static final String SIGNING_CERT_SHA256="'+$fingerprint+'"; }'),$encoding)
    $files = @(Get-ChildItem "$base/java" -Recurse -File -Filter '*.java' |
        Where-Object { $_.Name -notin 'UpdateSource.java','SelfDeploySupervisor.java','GeneratedVersion.java' } |
        Select-Object -ExpandProperty FullName)
    $files += @(Get-ChildItem "$generated" -Recurse -File -Filter '*.java' |
        Where-Object { $_.Name -in 'IShizukuDisplayService.java','IShizukuUserService.java','GeneratedToolCatalog.java' } |
        Select-Object -ExpandProperty FullName)
    $files += @(Get-ChildItem -LiteralPath "$stage/gen",$PSScriptRoot -Recurse -Filter '*.java' -File | Select-Object -ExpandProperty FullName)
    $cp = (@($jar, "$repo/third_party/shizuku-api/13.1.5/annotation-1.3.0.jar") + $jars) -join ';'
    Invoke-ReleaseAndroidTool "$bin/javac.exe" (@('--release','8','-encoding','UTF-8','-cp',$cp,'-d',"$stage/classes") + $files)
    Invoke-ReleaseAndroidTool "$bin/jar.exe" @('--create','--file',"$stage/classes.jar",'--no-manifest','-C',"$stage/classes",'.')
    Invoke-ReleaseAndroidTool "$tools/d8.bat" (@('--lib',$jar,'--min-api','36','--output',"$stage/dex","$stage/classes.jar") + $jars)
    $zip = [IO.Compression.ZipFile]::Open("$stage/base.apk",'Update')
    try {
        foreach ($e in @($zip.Entries | Where-Object { $_.FullName.Contains('\') })) {
            $copy = $zip.CreateEntry($e.FullName.Replace('\','/'))
            $inputStream = $e.Open()
            $outputStream = $copy.Open()
            try { $inputStream.CopyTo($outputStream) } finally { $inputStream.Dispose(); $outputStream.Dispose() }
            $e.Delete()
        }
        [IO.Compression.ZipFileExtensions]::CreateEntryFromFile($zip,"$stage/dex/classes.dex",'classes.dex') | Out-Null
    } finally { $zip.Dispose() }
    Invoke-ReleaseAndroidTool "$tools/zipalign.exe" @('-f','4',"$stage/base.apk","$stage/aligned.apk")
}
try {
    New-IsolatedKey good
    New-IsolatedKey bad
    Invoke-ReleaseAndroidTool "$bin/keytool.exe" @('-exportcert','-alias','fixture','-storepass:env',
        'MOBILE_USE_FIXTURE_KEYPASS','-keystore',"$keyDir/good.p12",'-file',"$work/test.cer")
    $fingerprint = (Get-FileHash "$work/test.cer" -Algorithm SHA256).Hash.ToLowerInvariant()
    Invoke-ReleaseAndroidTool "$tools/aapt2.exe" @('compile','--dir',"$base/res",'-o',"$work/res.zip")
    & pnpm --dir "$android/web" exec vite build --outDir "$work/ui"
    if ($LASTEXITCODE -ne 0) { throw 'UI failed.' }
    New-IsolatedBuild newer $versions
    foreach ($variant in @('good','bad')) {
        $dest = "$artifacts/$variant"
        New-Item -ItemType Directory -Force -Path $dest | Out-Null
        $apk = "$dest/control.apk"
        Write-IsolatedApk "$work/$variant.apk" $variant "$work/newer/aligned.apk"
        Copy-Item "$work/$variant.apk" $apk
        $bytes = (Get-Item -LiteralPath $apk).Length
        Write-ReleaseJson "$dest/manifest.json" ([ordered]@{
            format='mobile-use-vnext-release'; version=1; source_commit=$commit; source_dirty=$false; maintenance_evidence=$false
            release_version=$versions.release_version; contract_version=$versions.contract_version
            build_target=@{goos='linux';goarch='arm64';cgo_enabled=$false}
            android=@{package=$package;version_name=$versions.release_version;version_code=$versions.android_version_code;signing_cert_sha256=$fingerprint}
            tool_catalog=$catalog; artifacts=@(@{name='control.apk';path='control.apk';bytes=$bytes;sha256=(Get-FileHash $apk -Algorithm SHA256).Hash.ToLowerInvariant()})
        })
        Write-ReleaseJson "$dest/release.json" ([ordered]@{
            id=1; tag_name=('v'+$versions.release_version); draft=$false; prerelease=$false
            published_at=[DateTime]::UtcNow.ToString('yyyy-MM-ddTHH:mm:ssZ')
            body=("# Update Fixture" + [Environment]::NewLine + [Environment]::NewLine + "在关于页检查新版本，下载完成后可在空闲时安装。")
            assets=@(@{id=1;name='manifest.json';state='uploaded';size=(Get-Item "$dest/manifest.json").Length},
                @{id=2;name='control.apk';state='uploaded';size=$bytes})
        })
    }
    New-IsolatedBuild older $previous
    Write-IsolatedApk "$work/older.apk" good "$work/older/aligned.apk"
    Write-Output "Fixture: $work/older.apk"
} finally {
    $env:JAVA_HOME=$oldHome
    $env:MOBILE_USE_FIXTURE_KEYPASS=$null
}
