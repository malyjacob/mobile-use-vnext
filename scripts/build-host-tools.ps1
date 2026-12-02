#Requires -Version 5.1
param(
    [switch]$VerifyOnly,
    [switch]$AllowDirtySource
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$repository = [IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
. (Join-Path $PSScriptRoot 'release-apk.ps1')
$buildRoot = Join-Path $repository 'build'
$manifestPath = Join-Path $buildRoot 'host-tools-manifest.json'
$probePath = Join-Path $buildRoot 'mcp-probe.exe'
$manifestFormat = 'mobile-use-vnext-host-tools'

function Get-ProbeRecord {
    param([string]$Path)
    return [ordered]@{
        name = 'mcp-probe'
        path = 'mcp-probe.exe'
        sha256 = (Get-FileHash -LiteralPath $Path -Algorithm SHA256).Hash.ToLowerInvariant()
        bytes = (Get-Item -LiteralPath $Path).Length
    }
}

function Publish-StagedFile {
    param([string]$StagedPath, [string]$DestinationPath, [string]$BackupPath)
    if (Test-Path -LiteralPath $DestinationPath -PathType Leaf) {
        [IO.File]::Replace($StagedPath, $DestinationPath, $BackupPath, $true)
    } else {
        [IO.File]::Move($StagedPath, $DestinationPath)
    }
}

function Publish-HostRelease {
    param([string]$StagedProbe, [string]$StagedManifest)
    $id = [guid]::NewGuid().ToString('N')
    $probeBackup = Join-Path $buildRoot ".mcp-probe.exe.previous-$id"
    $manifestBackup = Join-Path $buildRoot ".host-tools-manifest.json.previous-$id"
    $hadProbe = Test-Path -LiteralPath $probePath -PathType Leaf
    Publish-StagedFile $StagedProbe $probePath $probeBackup
    try {
        Publish-StagedFile $StagedManifest $manifestPath $manifestBackup
    } catch {
        if ($hadProbe) {
            [IO.File]::Replace($probeBackup, $probePath, $null, $true)
        } else {
            [IO.File]::Delete($probePath)
        }
        throw
    }
    foreach ($backup in @($probeBackup, $manifestBackup)) {
        if ([IO.File]::Exists($backup)) {
            try { [IO.File]::Delete($backup) }
            catch { Write-Warning "Previous host output remains at $backup." }
        }
    }
}

function Test-PhoneManifestCompanion {
    param($HostManifest)
    $phonePath = Join-Path $buildRoot 'release/manifest.json'
    & (Join-Path $PSScriptRoot 'verify-manifest.ps1') -Manifest $phonePath
    if ($LASTEXITCODE -ne 0) { throw 'The companion phone release failed verification.' }
    $phone = Get-Content -LiteralPath $phonePath -Raw | ConvertFrom-Json
    if ($phone.release_version -cne $HostManifest.release_version -or
            $phone.contract_version -ne $HostManifest.contract_version -or
            $phone.source_commit -cne $HostManifest.source_commit -or
            $phone.tool_catalog.count -ne $HostManifest.tool_catalog.count -or
            $phone.tool_catalog.sha256 -cne $HostManifest.tool_catalog.sha256) {
        throw 'The verified phone release does not match the host release, source or tool catalog.'
    }
}

function Test-HostManifest {
    param($Versions, $Source, $Catalog)
    $manifest = Get-Content -LiteralPath $manifestPath -Raw | ConvertFrom-Json
    if ($manifest.format -cne $manifestFormat -or $manifest.version -ne 1 -or
            $manifest.release_version -cne $Versions.release_version -or $manifest.contract_version -ne $Versions.contract_version) {
        throw 'Host manifest format, release or contract does not match the release source.'
    }
    if ($manifest.source_dirty -isnot [bool] -or $manifest.source_dirty -or $Source.Dirty -or
            $manifest.source_commit -cne $Source.Commit) {
        throw 'Host manifest verification requires the clean committed source tree that produced it.'
    }
    if ($manifest.build_target.goos -cne 'windows' -or $manifest.build_target.goarch -cne 'amd64' -or
            $manifest.build_target.cgo_enabled -isnot [bool] -or $manifest.build_target.cgo_enabled -or
            $manifest.go_experiment -cne 'jsonv2') {
        throw 'Host manifest must describe a windows/amd64 build with CGO disabled and GOEXPERIMENT=jsonv2.'
    }
    if ($manifest.tool_catalog.count -ne $Catalog.count -or $manifest.tool_catalog.sha256 -cne $Catalog.sha256) {
        throw 'Host manifest tool catalog does not match the source catalog.'
    }
    $actual = Get-ProbeRecord $probePath
    if (@($manifest.artifacts).Count -ne 1 -or $manifest.artifacts[0].name -cne $actual.name -or
            $manifest.artifacts[0].path -cne $actual.path -or $manifest.artifacts[0].bytes -ne $actual.bytes -or
            $manifest.artifacts[0].sha256 -cne $actual.sha256) {
        throw 'Host manifest must list only mcp-probe.exe and match its on-disk size and SHA-256.'
    }
    Test-PhoneManifestCompanion $manifest
    Write-Output ("PASS host-tools manifest={0} release={1} contract={2} source_commit={3} tool_catalog={4}/{5} probe_sha256={6}" -f
        $manifestPath, $manifest.release_version, $manifest.contract_version, $Source.Commit,
        $Catalog.count, $Catalog.sha256, $actual.sha256)
}

function Invoke-HostBuild {
    param($Versions, $Source, $Catalog)
    New-Item -ItemType Directory -Path $buildRoot -Force | Out-Null
    $staging = Join-Path $buildRoot ('.host-tools-' + [guid]::NewGuid().ToString('N'))
    New-Item -ItemType Directory -Path $staging | Out-Null
    $previous = @{
        GOEXPERIMENT = $env:GOEXPERIMENT
        GOOS = $env:GOOS
        GOARCH = $env:GOARCH
        CGO_ENABLED = $env:CGO_ENABLED
    }
    Push-Location $repository
    try {
        $env:GOEXPERIMENT = 'jsonv2'
        $env:GOOS = 'windows'
        $env:GOARCH = 'amd64'
        $env:CGO_ENABLED = '0'
        $stagedProbe = Join-Path $staging 'mcp-probe.exe'
        $ldflags = '-s -w -X github.com/malyjacob/mobile-use-vnext/internal/protocol.ReleaseVersion=' + $Versions.release_version
        & go build -trimpath -buildvcs=false -ldflags $ldflags -o $stagedProbe ./scripts/mcp-probe
        if ($LASTEXITCODE -ne 0) { throw 'Go build failed for mcp-probe.' }
        $goVersion = (& go env GOVERSION).Trim()
        if ($LASTEXITCODE -ne 0 -or $goVersion -eq '') { throw 'go env GOVERSION failed.' }
        $finished = Get-ReleaseSourceState $repository
        if ($finished.Commit -cne $Source.Commit -or ($finished.Dirty -and -not $AllowDirtySource)) {
            throw 'Source changed during the host probe build.'
        }
        $artifact = Get-ProbeRecord $stagedProbe
        $manifest = [ordered]@{
            format = $manifestFormat
            version = 1
            release_version = $Versions.release_version
            contract_version = $Versions.contract_version
            source_commit = $Source.Commit
            source_dirty = ($Source.Dirty -or $finished.Dirty)
            built_at = (Get-Date).ToUniversalTime().ToString('yyyy-MM-ddTHH:mm:ssZ')
            go_version = $goVersion
            go_experiment = 'jsonv2'
            build_target = [ordered]@{ goos = 'windows'; goarch = 'amd64'; cgo_enabled = $false }
            tool_catalog = $Catalog
            artifacts = @($artifact)
        }
        $stagedManifest = Join-Path $staging 'host-tools-manifest.json'
        Write-ReleaseJson $stagedManifest $manifest
        Publish-HostRelease $stagedProbe $stagedManifest
        Write-Output ("RESULT PASS host-tools manifest={0} release={1} contract={2} source_commit={3} source_dirty={4} probe_sha256={5}" -f
            $manifestPath, $manifest.release_version, $manifest.contract_version, $manifest.source_commit,
            $manifest.source_dirty, $artifact.sha256)
    } finally {
        Pop-Location
        foreach ($key in $previous.Keys) {
            [Environment]::SetEnvironmentVariable($key, $previous[$key], 'Process')
        }
        try {
            Remove-Item -LiteralPath $staging -Recurse -Force
        } catch {
            Write-Warning "Unable to remove previous host output in $staging."
        }
    }
}

try {
    if ($VerifyOnly -and $AllowDirtySource) { throw '-AllowDirtySource is valid only for development builds.' }
    $source = Get-ReleaseSourceState $repository
    if ($source.Dirty -and -not $AllowDirtySource) { throw 'The host release requires a clean committed source tree.' }
    & (Join-Path $PSScriptRoot 'generate-version.ps1') -Check | Out-Null
    if ($LASTEXITCODE -ne 0) { throw 'Generated version files are stale.' }
    $versions = Get-Content -LiteralPath (Join-Path $repository 'release/versions.json') -Raw | ConvertFrom-Json
    $catalog = Get-ReleaseCatalog $repository
    if ($VerifyOnly) {
        Test-HostManifest $versions $source $catalog
    } else {
        Invoke-HostBuild $versions $source $catalog
    }
    exit 0
} catch {
    Write-Output ('FAIL host tools: ' + $_.Exception.Message)
    exit 1
}
