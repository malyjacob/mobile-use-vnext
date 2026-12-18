#Requires -Version 5.1
param(
    [Parameter(Mandatory = $true)] [string]$Manifest,
    [string]$SdkRoot = 'D:\Android\Sdk',
    [string]$JdkRoot = 'D:\Android\Jdk\17',
    [string]$BuildToolsVersion = '36.0.0'
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$repository = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
. (Join-Path $PSScriptRoot 'release-apk.ps1')

$previousJavaHome = $env:JAVA_HOME
try {
    $env:JAVA_HOME = $JdkRoot
    $manifestPath = if ([IO.Path]::IsPathRooted($Manifest)) {
        [IO.Path]::GetFullPath($Manifest)
    } else {
        [IO.Path]::GetFullPath((Join-Path $repository $Manifest))
    }
    $release = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
    $versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
    if ($release.format -cne 'mobile-use-vnext-release' -or $release.version -ne 1 -or
            ($null -ne $release.PSObject.Properties['complete'] -and $release.complete -cne $true)) {
        throw 'Unrecognized or incomplete phone release manifest.'
    }
    if ($release.release_version -cne $versions.release_version -or $release.contract_version -ne $versions.contract_version -or
            $release.android.package -cne 'com.mobileuse.vnext' -or $release.android.version_name -cne $versions.release_version -or
            $release.android.version_code -ne $versions.android_version_code) {
        throw 'Manifest release, contract or Android identity does not match the version source.'
    }
    if ($null -eq $release.PSObject.Properties['mcp'] -or $null -eq $release.mcp) {
        throw 'Manifest mcp protocol fields are missing.'
    }
    $mcp = $release.mcp
    if ($mcp.sdk -isnot [string] -or $mcp.protocol -isnot [string] -or
            $mcp.sdk -cne 'github.com/modelcontextprotocol/go-sdk v1.8.0' -or
            $mcp.protocol -cne '2026-07-28') {
        throw 'Manifest mcp sdk or protocol does not match the supported MCP transport identity.'
    }
    $expectedSupportedProtocols = @('2026-07-28', '2025-11-25', '2025-06-18')
    if ($null -eq $mcp.PSObject.Properties['supported_protocols'] -or
            $null -eq $mcp.supported_protocols -or
            -not ($mcp.supported_protocols -is [System.Array])) {
        throw 'Manifest mcp supported_protocols must be an ordered array.'
    }
    $supportedProtocols = @($mcp.supported_protocols)
    if ($supportedProtocols.Count -ne $expectedSupportedProtocols.Count) {
        throw 'Manifest mcp supported_protocols does not match the supported version list.'
    }
    for ($index = 0; $index -lt $expectedSupportedProtocols.Count; $index++) {
        if ($supportedProtocols[$index] -isnot [string] -or
                $supportedProtocols[$index] -cne $expectedSupportedProtocols[$index]) {
            throw 'Manifest mcp supported_protocols must list the exact ordered supported versions.'
        }
    }
    if ($release.build_target.goos -cne 'linux' -or $release.build_target.goarch -cne 'arm64' -or
            $release.build_target.cgo_enabled -isnot [bool] -or $release.build_target.cgo_enabled -or
            $release.go_experiment -cne 'jsonv2') {
        throw 'Manifest build target does not match the Android Go payloads.'
    }
    if ($release.maintenance_evidence -isnot [bool]) { throw 'Manifest maintenance_evidence must be boolean.' }
    $source = Get-ReleaseSourceState $repository
    if ($source.Dirty -or $release.source_dirty -isnot [bool] -or $release.source_dirty -or
            $release.source_commit -cne $source.Commit) {
        throw 'Verification requires the clean committed source tree that produced the release.'
    }
    & (Join-Path $PSScriptRoot 'generate-version.ps1') -Check | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Generated version files are stale.' }

    $artifactDirectory = Split-Path -Parent $manifestPath
    $files = @(Get-ChildItem -LiteralPath $artifactDirectory -Force)
    if (@($release.artifacts).Count -ne 1 -or $release.artifacts[0].name -cne 'control.apk' -or
            $release.artifacts[0].path -cne 'control.apk' -or (Split-Path -Leaf $manifestPath) -cne 'manifest.json' -or
            $files.Count -ne 2 -or @($files | Where-Object { $_.PSIsContainer -or
                $_.Name -cnotin @('control.apk', 'manifest.json') -or ($_.Attributes -band [IO.FileAttributes]::ReparsePoint) }).Count -ne 0) {
        throw 'Phone release directory must contain only control.apk and manifest.json.'
    }
    $apk = Join-Path $artifactDirectory 'control.apk'
    $artifact = $release.artifacts[0]
    if ($artifact.bytes -ne (Get-Item -LiteralPath $apk).Length -or
            $artifact.sha256 -cne (Get-FileHash -LiteralPath $apk -Algorithm SHA256).Hash.ToLowerInvariant()) {
        throw 'control.apk size or SHA-256 does not match the release manifest.'
    }
    $catalog = Get-ReleaseCatalog $repository
    if ($release.tool_catalog.count -ne $catalog.count -or $release.tool_catalog.sha256 -cne $catalog.sha256) {
        throw 'Manifest tool catalog does not match the source catalog.'
    }
    $expected = @{
        release_version = $versions.release_version
        contract_version = $versions.contract_version
        android_version_code = $versions.android_version_code
        maintenance_evidence = $release.maintenance_evidence
        source_commit = $source.Commit
        tool_catalog = $catalog
    }
    Assert-ReleaseApk -Apk $apk -BuildTools (Join-Path $SdkRoot "build-tools/$BuildToolsVersion") `
        -Repository $repository -Expected $expected -SigningFingerprint $release.android.signing_cert_sha256

    Write-Output ("PASS manifest={0} release={1} contract={2} vc={3} source_commit={4} tool_catalog={5}/{6} signer={7}" -f
        $manifestPath, $release.release_version, $release.contract_version, $release.android.version_code,
        $source.Commit, $catalog.count, $catalog.sha256, $release.android.signing_cert_sha256)
    exit 0
} catch {
    Write-Output ('FAIL manifest verification: ' + $_.Exception.Message)
    exit 1
} finally {
    $env:JAVA_HOME = $previousJavaHome
}
