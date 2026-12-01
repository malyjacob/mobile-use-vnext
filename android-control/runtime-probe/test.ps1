# Host JVM tests for the probe's pure-Java stream boundary. No Android SDK and no
# device are required: only javac/java from the JDK and the two pure sources.
param(
    [string]$JdkRoot = 'D:/Android/Jdk/17'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$javac = Join-Path $JdkRoot 'bin/javac.exe'
$java = Join-Path $JdkRoot 'bin/java.exe'
foreach ($required in @($javac, $java)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required JDK file is missing: $required"
    }
}

$sources = @(
    'app/src/main/java/com/mobileuse/vnext/probe/ProbeSample.java',
    'app/src/main/java/com/mobileuse/vnext/probe/BoundedStreamReader.java',
    'app/src/main/java/com/mobileuse/vnext/probe/StreamVerdict.java'
) | ForEach-Object { Join-Path $PSScriptRoot $_ }
$tests = @(
    'tests/com/mobileuse/vnext/probe/BoundedStreamReaderTest.java',
    'tests/com/mobileuse/vnext/probe/StreamVerdictTest.java'
) | ForEach-Object { Join-Path $PSScriptRoot $_ }

foreach ($required in ($sources + $tests)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required probe JVM source is missing: $required"
    }
}

$testDirectory = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..\build-probe\probe-test'))
$classesDirectory = Join-Path $testDirectory 'classes'
if (Test-Path -LiteralPath $classesDirectory) {
    Remove-Item -LiteralPath $classesDirectory -Recurse -Force
}
New-Item -ItemType Directory -Path $classesDirectory -Force | Out-Null

& $javac "-J-Djava.io.tmpdir=$testDirectory" --release 8 -encoding UTF-8 `
    -d $classesDirectory ($sources + $tests)
if ($LASTEXITCODE -ne 0) {
    throw "Probe JVM test compilation failed with exit code $LASTEXITCODE"
}

foreach ($testClass in @(
        'com.mobileuse.vnext.probe.BoundedStreamReaderTest',
        'com.mobileuse.vnext.probe.StreamVerdictTest')) {
    & $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory $testClass
    if ($LASTEXITCODE -ne 0) {
        throw "$testClass failed with exit code $LASTEXITCODE"
    }
}