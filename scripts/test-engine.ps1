param(
    [int]$TimeoutMinutes = 20,
    [int]$ThrottleLimit = 6
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest

# Engine package groups are the fixed Test-prefix letter sets. They are
# deliberately disjoint and their union covers every top-level Test name. The
# A and S letters each carry roughly a quarter of the package, so they run alone;
# the remaining letters are balanced across four groups by measured time.
$groups = @(
    @{ Name = 'G1'; Pattern = '^Test[A]' },
    @{ Name = 'G2'; Pattern = '^Test[B-I]' },
    @{ Name = 'G3'; Pattern = '^Test[J-P]' },
    @{ Name = 'G4'; Pattern = '^Test[QRU-Z]' },
    @{ Name = 'G5'; Pattern = '^Test[S]' },
    @{ Name = 'G6'; Pattern = '^Test[T]' }
)

if ($TimeoutMinutes -lt 1) {
    throw "TimeoutMinutes must be at least 1"
}
if ($ThrottleLimit -lt 1) {
    throw "ThrottleLimit must be at least 1"
}

$repoRoot = [System.IO.Path]::GetFullPath((Join-Path $PSScriptRoot '..'))
$env:GOEXPERIMENT = 'jsonv2'

Push-Location $repoRoot
try {
    # 1. Enumerate every top-level test with the exact case-sensitive prefix.
    $listing = & go test ./internal/engine -list '^Test' 2>&1
    if ($LASTEXITCODE -ne 0) {
        $listing | Write-Host
        throw "go test -list failed with code $LASTEXITCODE"
    }
    $names = @($listing | Where-Object { $_ -cmatch '^Test' })
    if ($names.Count -eq 0) {
        throw "no top-level Test functions were listed"
    }

    # 2. Require exactly one group per test and a complete union. A new test name
    # that matches no group (for example an underscore or lowercase first letter)
    # or matches two groups fails here before any test runs.
    $unmatched = @()
    $overlapping = @()
    foreach ($name in $names) {
        $matches = @($groups | Where-Object { [regex]::IsMatch($name, $_.Pattern) })
        if ($matches.Count -eq 0) {
            $unmatched += $name
        } elseif ($matches.Count -gt 1) {
            $overlapping += "$name -> $($matches.Name -join ',')"
        }
    }
    if ($unmatched.Count -gt 0) {
        throw "tests match no group: $($unmatched -join ', ')"
    }
    if ($overlapping.Count -gt 0) {
        throw "tests match more than one group: $($overlapping -join '; ')"
    }

    $expected = 0
    foreach ($group in $groups) {
        $count = @($names | Where-Object { $_ -cmatch $group.Pattern }).Count
        if ($count -eq 0) {
            throw "$($group.Name) matches no test"
        }
        $group.Count = $count
        $expected += $count
    }
    if ($expected -ne $names.Count) {
        throw "group union $expected does not equal listed tests $($names.Count)"
    }
    Write-Host ("engine tests: {0} top-level names, 6 disjoint groups, timeout {1}m" -f $names.Count, $TimeoutMinutes)

    # 3. Run the groups concurrently in bounded batches. Each group is one
    # independent go test process with its own count and timeout.
    $results = @()
    for ($offset = 0; $offset -lt $groups.Count; $offset += $ThrottleLimit) {
        $batch = @($groups[$offset..([Math]::Min($offset + $ThrottleLimit, $groups.Count) - 1)])
        $jobs = @()
        foreach ($group in $batch) {
            $jobs += Start-Job -ScriptBlock {
                param($WorkDir, $Name, $Pattern, $Minutes)
                Set-Location $WorkDir
                $env:GOEXPERIMENT = 'jsonv2'
                $watch = [System.Diagnostics.Stopwatch]::StartNew()
                $output = & go test ./internal/engine -run $Pattern -count=1 -timeout "$($Minutes)m" 2>&1
                $code = $LASTEXITCODE
                $watch.Stop()
                [pscustomobject]@{
                    Name = $Name
                    Pattern = $Pattern
                    ExitCode = $code
                    Seconds = [Math]::Round($watch.Elapsed.TotalSeconds, 1)
                    Output = ($output -join [Environment]::NewLine)
                }
            } -ArgumentList $repoRoot, $group.Name, $group.Pattern, $TimeoutMinutes
        }
        foreach ($job in $jobs) {
            $results += Receive-Job -Job $job -Wait
            Remove-Job -Job $job
        }
    }

    # 4. Report every group and fail if any group failed.
    $failed = $false
    foreach ($result in $results | Sort-Object Name) {
        $status = if ($result.ExitCode -eq 0) { 'ok' } else { "FAIL($($result.ExitCode))" }
        Write-Host ("{0} {1} {2}s tests={3}" -f $result.Name, $status, $result.Seconds,
            (@($names | Where-Object { $_ -cmatch $result.Pattern }).Count))
        if ($result.ExitCode -ne 0) {
            $failed = $true
            Write-Host $result.Output
        }
    }
    if ($failed) {
        exit 1
    }
    exit 0
}
finally {
    Pop-Location
}