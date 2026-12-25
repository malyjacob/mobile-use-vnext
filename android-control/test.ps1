# 控制 App 的测试入口：纯 JVM 单测 + 前端 tsc/Vitest。
# 加 -SkipWeb 只运行纯 JVM 测试。
param(
    [string]$JdkRoot = 'D:/Android/Jdk/17',
    [switch]$SkipWeb
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

$javac = Join-Path $JdkRoot 'bin/javac.exe'
$java = Join-Path $JdkRoot 'bin/java.exe'
$gateSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/DisplayAttemptGate.java'
$messageListSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/MessageList.java'
$messageStoreCodecSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/MessageStoreCodec.java'
$webAssetPathSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/WebAssetPath.java'
$themeLogicSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/ThemeLogic.java'
$overlayPaletteSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/OverlayPalette.java'
$overlayLogicSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/OverlayLogic.java'
$previewLogicSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewLogic.java'
$previewContentSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewContent.java'
$previewContentTrackerSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewContentTracker.java'
$displayRotationMatrixSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/DisplayRotationMatrix.java'
$previewHudWireRulesSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewHudWireRules.java'
$previewHudGeometrySource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewHudGeometry.java'
$previewHudTrackerSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewHudTracker.java'
$previewSyncCadenceSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/PreviewSyncCadence.java'
$rootDisplayProtocolSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/RootDisplayProtocol.java'
$uiSnapshotCodecSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/UiSnapshotCodec.java'
$controlCopySource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/ControlCopy.java'
$controlWireRulesSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/ControlWireRules.java'
$utcOffsetCalibrationSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/UtcOffsetCalibration.java'
$verifyEpochSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/VerifyEpoch.java'
$displaySyncWakeSchedulerSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/DisplaySyncWakeScheduler.java'
$stopSyncPolicySource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/StopSyncPolicy.java'
$shizukuServiceRulesSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuServiceRules.java'
$shizukuBinderInputRunnerSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuBinderInputRunner.java'
$shizukuBinderCommandRunnerSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuBinderCommandRunner.java'
$shizukuU2HttpSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuU2Http.java'
$previewForegroundSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/PreviewForeground.java'
$managedFdStreamSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ManagedFdStream.java'
$shizukuHierarchyXmlSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXml.java'
$shizukuHierarchyEvidenceSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyEvidence.java'
$shizukuGestureRulesSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuGestureRules.java'
$shizukuBridgeRulesSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/ShizukuBridgeRules.java'
$selfDeployStatusSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployStatus.java'
$selfDeployUiSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployUi.java'
$diagnosticRedactorSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/DiagnosticTextRedactor.java'
$selfDeployPolicySource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployPolicy.java'
$selfDeployTokensSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployTokens.java'
$selfDeployConfigDocumentSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployConfigDocument.java'
$selfDeployRecoverySource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/SelfDeployRecovery.java'
$logBundleExporterSource = Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/LogBundleExporter.java'
$gateTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/control/DisplayAttemptGateTest.java'
$messageListTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/MessageListTest.java'
$messageStoreCodecTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/MessageStoreCodecTest.java'
$webAssetPathTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/WebAssetPathTest.java'
$themeLogicTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/ThemeLogicTest.java'
$overlayPaletteTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/OverlayPaletteTest.java'
$overlayLogicTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/OverlayLogicTest.java'
$uiSnapshotCodecTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/UiSnapshotCodecTest.java'
$controlCopyTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/ControlCopyTest.java'
$controlWireRulesTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/ControlWireRulesTest.java'
$utcOffsetCalibrationTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/UtcOffsetCalibrationTest.java'
$previewLogicTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewLogicTest.java'
$previewContentTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewContentTest.java'
$previewHudWireRulesTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewHudWireRulesTest.java'
$previewHudGeometryTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewHudGeometryTest.java'
$previewHudTrackerTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewHudTrackerTest.java'
$previewSyncCadenceTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewSyncCadenceTest.java'
$displayRotationMatrixTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/DisplayRotationMatrixTest.java'
$displayRotationPolicyTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/DisplayRotationPolicyTest.java'
$rootDisplayConnectionRotationTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/RootDisplayConnectionRotationTest.java'
$virtualDisplayHostRotationSyncTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/VirtualDisplayHostRotationSyncTest.java'
$previewOverlayLayoutTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/PreviewOverlayLayoutTest.java'
$verifyEpochTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/VerifyEpochTest.java'
$displaySyncWakeSchedulerTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/DisplaySyncWakeSchedulerTest.java'
$stopSyncPolicyTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/StopSyncPolicyTest.java'
$shizukuRulesTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuRulesTest.java'
$shizukuBinderInputRunnerTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuBinderInputRunnerTest.java'
$shizukuBinderCommandRunnerTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuBinderCommandRunnerTest.java'
$shizukuU2HttpTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuU2HttpTest.java'
$managedFdStreamTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ManagedFdStreamTest.java'
$shizukuHierarchyXmlTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuHierarchyXmlTest.java'
$shizukuGestureRulesTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/shizuku/ShizukuGestureRulesTest.java'
$shizukuBridgeRulesTest = Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/ShizukuBridgeRulesTest.java'
$selfDeployPolicyTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/SelfDeployPolicyTest.java'
$selfDeployTokensTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/SelfDeployTokensTest.java'
$selfDeployRecoveryTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/SelfDeployRecoveryTest.java'
$logBundleExporterTest = Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/LogBundleExporterTest.java'
$testDirectory = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot 'build/test'))
$classesDirectory = Join-Path $testDirectory 'classes'
$webDirectory = Join-Path $PSScriptRoot 'web'

if (-not $SkipWeb) {
    $nodeCommand = Get-Command node -ErrorAction SilentlyContinue
    $pnpmCommand = Get-Command pnpm -ErrorAction SilentlyContinue
    if ($null -eq $nodeCommand -or $null -eq $pnpmCommand) {
        throw "前端测试需要 Node 24 与 pnpm 11，但当前主机未找到 node 或 pnpm。请安装 Node 24 / pnpm 11 后重试，或显式使用 -SkipWeb 只运行纯 JVM 测试。"
    }
    $webNodeModules = Join-Path $webDirectory 'node_modules'
    if (-not (Test-Path -LiteralPath $webNodeModules -PathType Container)) {
        throw "前端依赖未安装：$webNodeModules 不存在。请先执行 pnpm --dir android-control/web install，或显式使用 -SkipWeb 只运行纯 JVM 测试。"
    }
}

$updates = @('UpdateFailure', 'UpdateRelease', 'UpdateJson', 'UpdateTransfer',
    'UpdateDownloadLogic', 'UpdateLease', 'UpdatePolicy')
$sources = @(
    $gateSource,
    $messageListSource,
    $messageStoreCodecSource,
    (Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/MessageBannerLogic.java'),
    $webAssetPathSource,
    $themeLogicSource,
    $overlayPaletteSource,
    $overlayLogicSource,
    $previewLogicSource,
    $previewContentSource,
    $previewContentTrackerSource,
    $displayRotationMatrixSource,
    $previewHudWireRulesSource,
    $previewHudGeometrySource,
    $previewHudTrackerSource,
    $previewSyncCadenceSource,
    $rootDisplayProtocolSource,
    $uiSnapshotCodecSource,
    $controlCopySource,
    $controlWireRulesSource,
    $utcOffsetCalibrationSource,
    $verifyEpochSource,
    $displaySyncWakeSchedulerSource,
    $stopSyncPolicySource,
    $shizukuServiceRulesSource,
    $shizukuBinderInputRunnerSource,
    $shizukuBinderCommandRunnerSource,
    $shizukuU2HttpSource,
    $previewForegroundSource,
    $managedFdStreamSource,
    $shizukuHierarchyXmlSource,
    (Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequest.java'),
    $shizukuHierarchyEvidenceSource,
    $shizukuGestureRulesSource,
    $shizukuBridgeRulesSource,
    (Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/VisualSample.java'),
    (Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/VisualDeadline.java'),
    (Join-Path $PSScriptRoot 'app/src/main/java/com/mobileuse/vnext/shizuku/VisualThumbnailSampler.java'),
    $selfDeployStatusSource,
    $selfDeployUiSource,
    $diagnosticRedactorSource,
    $selfDeployPolicySource,
    $selfDeployTokensSource,
    $selfDeployConfigDocumentSource,
    $selfDeployRecoverySource,
    $logBundleExporterSource
)
$tests = @(
    $gateTest,
    $messageListTest,
    $messageStoreCodecTest,
    (Join-Path $PSScriptRoot 'tests/com/mobileuse/vnext/MessageBannerLogicTest.java'),
    $webAssetPathTest,
    $themeLogicTest,
    $overlayPaletteTest,
    $overlayLogicTest,
    $uiSnapshotCodecTest,
    $controlCopyTest,
    $controlWireRulesTest,
    $utcOffsetCalibrationTest,
    $previewLogicTest,
    $previewContentTest,
    $previewHudWireRulesTest,
    $previewHudGeometryTest,
    $previewHudTrackerTest,
    $previewSyncCadenceTest,
    $displayRotationMatrixTest,
    $displayRotationPolicyTest,
    $rootDisplayConnectionRotationTest,
    $virtualDisplayHostRotationSyncTest,
    $previewOverlayLayoutTest,
    $verifyEpochTest,
    $displaySyncWakeSchedulerTest,
    $stopSyncPolicyTest,
    $shizukuRulesTest,
    $shizukuBinderInputRunnerTest,
    $shizukuBinderCommandRunnerTest,
    $shizukuU2HttpTest,
    $managedFdStreamTest,
    $shizukuHierarchyXmlTest,
    (Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/ShizukuSourceRequestTest.java'),
    $shizukuGestureRulesTest,
    $shizukuBridgeRulesTest,
    (Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/VisualSampleTest.java'),
    (Join-Path $PSScriptRoot 'app/src/test/java/com/mobileuse/vnext/shizuku/VisualThumbnailSamplerTest.java'),
    $selfDeployPolicyTest,
    $selfDeployTokensTest,
    $selfDeployRecoveryTest,
    $logBundleExporterTest
)

foreach ($name in $updates) {
    $sources += Join-Path $PSScriptRoot "app/src/main/java/com/mobileuse/vnext/$name.java"
}
$updateTests = @('UpdateDownloadLogicTest', 'UpdatePolicyTest')
foreach ($name in $updateTests) {
    $tests += Join-Path $PSScriptRoot "tests/com/mobileuse/vnext/$name.java"
}
foreach ($required in ($sources + $tests)) {
    if (-not (Test-Path -LiteralPath $required -PathType Leaf)) {
        throw "Required JVM test file is missing: $required"
    }
}

# Compile only the pure-Java production logic and its JVM tests. This phase needs
# no Android SDK, device, or dependency download. Do not clean any path; all
# generated files stay in build/test.
New-Item -ItemType Directory -Path $classesDirectory -Force | Out-Null
& $javac "-J-Djava.io.tmpdir=$testDirectory" --release 8 -encoding UTF-8 `
    -d $classesDirectory $sources $tests
if ($LASTEXITCODE -ne 0) {
    throw "JVM test compilation failed with exit code $LASTEXITCODE"
}

foreach ($name in $updateTests) {
    & $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory "com.mobileuse.vnext.$name"
    if ($LASTEXITCODE -ne 0) { throw "$name failed with exit code $LASTEXITCODE" }
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.DisplayAttemptGateTest
if ($LASTEXITCODE -ne 0) {
    throw "DisplayAttemptGateTest failed with exit code $LASTEXITCODE"
}

& $java -cp $classesDirectory com.mobileuse.vnext.MessageBannerLogicTest
if ($LASTEXITCODE -ne 0) { throw 'MessageBannerLogicTest failed' }
& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.MessageListTest
if ($LASTEXITCODE -ne 0) {
    throw "MessageListTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.MessageStoreCodecTest
if ($LASTEXITCODE -ne 0) {
    throw "MessageStoreCodecTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.WebAssetPathTest
if ($LASTEXITCODE -ne 0) {
    throw "WebAssetPathTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.ThemeLogicTest
if ($LASTEXITCODE -ne 0) {
    throw "ThemeLogicTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.OverlayPaletteTest
if ($LASTEXITCODE -ne 0) {
    throw "OverlayPaletteTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.OverlayLogicTest
if ($LASTEXITCODE -ne 0) {
    throw "OverlayLogicTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.UiSnapshotCodecTest
if ($LASTEXITCODE -ne 0) {
    throw "UiSnapshotCodecTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.ControlCopyTest
if ($LASTEXITCODE -ne 0) {
    throw "ControlCopyTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.ControlWireRulesTest
if ($LASTEXITCODE -ne 0) {
    throw "ControlWireRulesTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.UtcOffsetCalibrationTest
if ($LASTEXITCODE -ne 0) {
    throw "UtcOffsetCalibrationTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewLogicTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewLogicTest failed with exit code $LASTEXITCODE"
}
& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewContentTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewContentTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewHudWireRulesTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewHudWireRulesTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewHudGeometryTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewHudGeometryTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewHudTrackerTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewHudTrackerTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewSyncCadenceTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewSyncCadenceTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.DisplayRotationMatrixTest
if ($LASTEXITCODE -ne 0) {
    throw "DisplayRotationMatrixTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.DisplayRotationPolicyTest
if ($LASTEXITCODE -ne 0) {
    throw "DisplayRotationPolicyTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.RootDisplayConnectionRotationTest
if ($LASTEXITCODE -ne 0) {
    throw "RootDisplayConnectionRotationTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.VirtualDisplayHostRotationSyncTest
if ($LASTEXITCODE -ne 0) {
    throw "VirtualDisplayHostRotationSyncTest failed with exit code $LASTEXITCODE"
}

$androidResDirectory = Join-Path $PSScriptRoot 'app/src/main/res'
& $java "-Djava.io.tmpdir=$testDirectory" "-Dmobileuse.androidRes=$androidResDirectory" -cp $classesDirectory com.mobileuse.vnext.PreviewOverlayLayoutTest
if ($LASTEXITCODE -ne 0) {
    throw "PreviewOverlayLayoutTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.VerifyEpochTest
if ($LASTEXITCODE -ne 0) {
    throw "VerifyEpochTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.DisplaySyncWakeSchedulerTest
if ($LASTEXITCODE -ne 0) {
    throw "DisplaySyncWakeSchedulerTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.StopSyncPolicyTest
if ($LASTEXITCODE -ne 0) {
    throw "StopSyncPolicyTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuRulesTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuRulesTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuBinderInputRunnerTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuBinderInputRunnerTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuBinderCommandRunnerTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuBinderCommandRunnerTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" "-Dpreview.fixture=$PSScriptRoot/../internal/android/testdata/preview-activities.txt" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuU2HttpTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuU2HttpTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ManagedFdStreamTest
if ($LASTEXITCODE -ne 0) {
    throw "ManagedFdStreamTest failed with exit code $LASTEXITCODE"
}

foreach ($class in 'ShizukuSourceRequestTest') {
    & $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory "com.mobileuse.vnext.shizuku.$class"
    if ($LASTEXITCODE -ne 0) {
        throw "$class failed with exit code $LASTEXITCODE"
    }
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuHierarchyXmlTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuHierarchyXmlTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.ShizukuGestureRulesTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuGestureRulesTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.ShizukuBridgeRulesTest
if ($LASTEXITCODE -ne 0) {
    throw "ShizukuBridgeRulesTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.VisualSampleTest
if ($LASTEXITCODE -ne 0) { throw 'VisualSampleTest failed' }

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.shizuku.VisualThumbnailSamplerTest
if ($LASTEXITCODE -ne 0) { throw 'VisualThumbnailSamplerTest failed' }

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.SelfDeployPolicyTest
if ($LASTEXITCODE -ne 0) {
    throw "SelfDeployPolicyTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.SelfDeployTokensTest
if ($LASTEXITCODE -ne 0) {
    throw "SelfDeployTokensTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.SelfDeployRecoveryTest
if ($LASTEXITCODE -ne 0) {
    throw "SelfDeployRecoveryTest failed with exit code $LASTEXITCODE"
}

& $java "-Djava.io.tmpdir=$testDirectory" -cp $classesDirectory com.mobileuse.vnext.LogBundleExporterTest
if ($LASTEXITCODE -ne 0) {
    throw "LogBundleExporterTest failed with exit code $LASTEXITCODE"
}

# The adapter fixture targets the production class compiled against android.jar.
& (Join-Path $PSScriptRoot 'test-hierarchy-adapter.ps1') -JdkRoot $JdkRoot

# Front-end checks run only after every JVM test passed; never silently skip them.
if (-not $SkipWeb) {
    & pnpm --dir $webDirectory exec tsc --noEmit
    if ($LASTEXITCODE -ne 0) {
        throw "Front-end TypeScript check 'tsc --noEmit' failed with exit code $LASTEXITCODE"
    }
    & pnpm --dir $webDirectory test
    if ($LASTEXITCODE -ne 0) {
        throw "Front-end Vitest suite failed with exit code $LASTEXITCODE"
    }
}
