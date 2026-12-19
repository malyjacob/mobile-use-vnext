# Compile the production adapter against the real SDK first. At runtime replace
# only its Android input objects with deterministic, device-free test doubles.
param(
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$Platform = 'android-37.0'
)
$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$main = Join-Path $PSScriptRoot 'app/src/main/java'
$test = Join-Path $PSScriptRoot 'app/src/adapterTest/java'
$androidJar = Join-Path $SdkRoot "platforms/$Platform/android.jar"
$classes = Join-Path $PSScriptRoot 'build/test/adapter'
$doubles = Join-Path $PSScriptRoot 'build/test/adapter-fixtures'
foreach ($folder in @($classes,$doubles)) {
    New-Item -ItemType Directory -Force -Path $folder | Out-Null
}
$javac = Join-Path $JdkRoot 'bin/javac.exe'
& $javac --release 8 -encoding UTF-8 -cp $androidJar -sourcepath $main -d $classes (Join-Path $main 'com/mobileuse/vnext/shizuku/ShizukuHierarchyDumper.java')
if ($LASTEXITCODE -ne 0) { throw 'Production adapter did not compile against the SDK.' }
$files = @(Get-ChildItem -LiteralPath $test -Filter '*.java' -Recurse | Select-Object -ExpandProperty FullName)
& $javac --release 8 -encoding UTF-8 -cp "$classes;$androidJar" -d $doubles @files
if ($LASTEXITCODE -ne 0) { throw 'Adapter test compilation failed.' }
$xml = Join-Path $doubles 'synthetic-hierarchy.xml'
& (Join-Path $JdkRoot 'bin/java.exe') -cp "$doubles;$classes;$androidJar" com.mobileuse.vnext.shizuku.AndroidNodeAdapterTest $xml
if ($LASTEXITCODE -ne 0) { throw 'AndroidNodeAdapterTest failed.' }
$oldFixture = $env:MOBILE_USE_ADAPTER_TEST_XML
$oldExperiment = $env:GOEXPERIMENT
Push-Location (Join-Path $PSScriptRoot '..')
try {
    $env:MOBILE_USE_ADAPTER_TEST_XML = $xml
    $env:GOEXPERIMENT = 'jsonv2'
    & go test ./internal/android -run '^TestAdapterXMLProjection$' -count=1
    if ($LASTEXITCODE -ne 0) { throw 'Cross-language adapter projection failed.' }
} finally {
    Pop-Location
    $env:MOBILE_USE_ADAPTER_TEST_XML = $oldFixture
    $env:GOEXPERIMENT = $oldExperiment
}
