<#
.SYNOPSIS
Runs the mobile-use E2E benchmark with a mandatory preflight and unconditional cleanup.

.DESCRIPTION
The script performs three phases:
1. Device/app/asset/probe/health preflight via setup-bench.ps1 -CheckOnly, followed by
   MCP token, initialize, virtual-display, and can_start checks via preflight_bench.py.
2. Inspect AI evaluation with the supplied model settings.
3. Cleanup via cleanup_bench.py in a finally block, whether the evaluation passes,
   fails, or throws.

.PARAMETER TaskIds
Comma-separated task ids. Empty means all 15 tasks.

.PARAMETER Model
Inspect AI model id. Defaults to the benchmark baseline deepseek/deepseek-flash.

.PARAMETER ModelBaseUrl
Optional OpenAI-compatible base URL, default https://api.deepseek.com/v1.

.PARAMETER ReasoningEffort
Optional reasoning effort. Defaults to max.

.PARAMETER LogDir
Inspect log directory. Defaults to eval/logs.

.PARAMETER Device
Optional ADB serial.

.PARAMETER CacheDir
Benchmark cache directory. Defaults to .state/eval-probe.

.PARAMETER McpUrl
Local MCP URL. Defaults to http://127.0.0.1:18883/mcp.

.PARAMETER HealthUrl
Local health URL. Defaults to http://127.0.0.1:18881/health.

.PARAMETER TokenFile
MCP token file. Defaults to .state/eval-probe/mcp_token.txt.

.PARAMETER PreflightOnly
Run all preflight checks and stop before starting any sample.
#>
param(
    [string]$TaskIds = "",
    [string]$Model = "deepseek/deepseek-flash",
    [string]$ModelBaseUrl = "https://api.deepseek.com/v1",
    [string]$ReasoningEffort = "max",
    [string]$LogDir = "eval/logs",
    [string]$Device = "",
    [string]$CacheDir = ".state/eval-probe",
    [string]$McpUrl = "http://127.0.0.1:18883/mcp",
    [string]$HealthUrl = "http://127.0.0.1:18881/health",
    [string]$TokenFile = "",
    [switch]$PreflightOnly
)

$ErrorActionPreference = "Stop"
Set-StrictMode -Version Latest

$ScriptDir = $PSScriptRoot
$EvalDir = Split-Path -Parent $ScriptDir
$RepoRoot = Split-Path -Parent $EvalDir

# PowerShell turns an unquoted "-TaskIds M01,T01,V01" into "M01 T01 V01";
# normalize both comma- and whitespace-separated input for Inspect.
if (-not [string]::IsNullOrWhiteSpace($TaskIds)) {
    $TaskIds = (($TaskIds -split "[,\s]+") | Where-Object { $_ }) -join ","
}
$Python = Join-Path $EvalDir ".venv\Scripts\python.exe"
$Inspect = Join-Path $EvalDir ".venv\Scripts\inspect.exe"
$SetupScript = Join-Path $ScriptDir "setup-bench.ps1"
$PreflightScript = Join-Path $ScriptDir "preflight_bench.py"
$CleanupScript = Join-Path $ScriptDir "cleanup_bench.py"

if ([string]::IsNullOrWhiteSpace($TokenFile)) {
    $TokenFile = Join-Path $RepoRoot ".state\eval-probe\mcp_token.txt"
}

if (-not (Test-Path -LiteralPath $Python -PathType Leaf)) {
    throw "Python venv not found: $Python (run 'uv sync' in eval/ first)"
}
if (-not (Test-Path -LiteralPath $Inspect -PathType Leaf)) {
    throw "Inspect CLI not found: $Inspect"
}

# DSH-style hosts may not propagate a user-level key into a fresh shell.
if (-not $env:DEEPSEEK_API_KEY) {
    $userKey = [Environment]::GetEnvironmentVariable("DEEPSEEK_API_KEY", "User")
    if ($userKey) {
        $env:DEEPSEEK_API_KEY = $userKey
    }
}
if (-not $PreflightOnly -and $Model -like "deepseek/*" -and -not $env:DEEPSEEK_API_KEY) {
    throw "DEEPSEEK_API_KEY is not set; refusing to start a DeepSeek benchmark run"
}

Push-Location $RepoRoot
try {
    Write-Host "[1/3] Running environment and app preflight..."
    & $SetupScript -CheckOnly -Device $Device -CacheDir $CacheDir -HealthUrl $HealthUrl
    if ($LASTEXITCODE -ne 0) {
        throw "setup-bench.ps1 -CheckOnly failed with exit code $LASTEXITCODE"
    }

    Write-Host "[1/3] Running runtime MCP preflight..."
    & $Python $PreflightScript --mcp-url $McpUrl --health-url $HealthUrl --token-file $TokenFile
    if ($LASTEXITCODE -ne 0) {
        throw "Runtime preflight failed with exit code $LASTEXITCODE; benchmark not started"
    }

    if ($PreflightOnly) {
        Write-Host "[PASS] Preflight only: benchmark was not started."
        exit 0
    }

    $inspectArgs = @(
        "eval", "eval/mobile_use_eval/tasks.py",
        "--model", $Model,
        "--max-samples", "1",
        "--log-dir", $LogDir,
        "-T", "token_file=$TokenFile"
    )
    if (-not [string]::IsNullOrWhiteSpace($ReasoningEffort)) {
        $inspectArgs += @("--reasoning-effort", $ReasoningEffort)
    }
    if (-not [string]::IsNullOrWhiteSpace($ModelBaseUrl)) {
        $inspectArgs += @("--model-base-url", $ModelBaseUrl)
    }
    if (-not [string]::IsNullOrWhiteSpace($TaskIds)) {
        $inspectArgs += @("-T", "task_ids=$TaskIds")
    }

    $runExit = 1
    $cleanupExit = 1
    try {
        Write-Host "[2/3] Running Inspect AI benchmark..."
        & $Inspect @inspectArgs
        $runExit = $LASTEXITCODE
        Write-Host "[2/3] Inspect AI exited with code $runExit"
    } finally {
        Write-Host "[3/3] Cleaning up benchmark app state..."
        & $Python $CleanupScript --device $Device
        $cleanupExit = $LASTEXITCODE
        if ($cleanupExit -ne 0) {
            Write-Error "Benchmark cleanup failed with exit code $cleanupExit"
        }
    }

    if ($cleanupExit -ne 0) {
        exit $cleanupExit
    }
    exit $runExit
} finally {
    Pop-Location
}
