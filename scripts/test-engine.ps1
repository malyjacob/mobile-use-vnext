param(
    [int]$TimeoutMinutes = 5,
    [int]$ThrottleLimit,
    [string]$TimingReportPath
)

$ErrorActionPreference = 'Stop'
Set-StrictMode -Version Latest
$wallClock = [System.Diagnostics.Stopwatch]::StartNew()

# Keep the original group numbers and split each group by stable test prefixes.
# Except carves a named test family out of a broader prefix group.
$groups = @(
    @{ Name = 'G1a'; Pattern = '^TestAct(?:Tap|Coordinate)' },
    @{ Name = 'G1b'; Pattern = '^TestAc'; Except = '^TestAct(?:Tap|Coordinate|Revalidate|Revalidation|Text|Point|Bubble|Recovery)' },
    @{ Name = 'G1c'; Pattern = '^Test(?:A(?:$|[^c])|ActRevalidate)'; Except = '^TestApp(?:Open|Close)' },
    @{ Name = 'G1d'; Pattern = '^Test(?:ActRevalidation|App(?:Open|Close))' },
    @{ Name = 'G2a'; Pattern = '^Test[BCF]' },
    @{ Name = 'G2b'; Pattern = '^Test[DEGH]' },
    @{ Name = 'G3a'; Pattern = '^Test(?:[J-O]|ProposalScroll)' },
    @{ Name = 'G3b'; Pattern = '^Test(?:P|ActBubble|ActRecovery)'; Except = '^TestProposalScroll' },
    @{ Name = 'G4a'; Pattern = '^Test(?:R|Sh)'; Except = '^TestRaw' },
    @{ Name = 'G4b'; Pattern = '^Test[W-Z]' },
    @{ Name = 'G5a'; Pattern = '^Test(?:I|Scroll(?:Effect|Safe|Axis))' },
    @{ Name = 'G5b'; Pattern = '^Test(?:Sc|[QUV])'; Except = '^TestScroll(?:Effect|Safe|Axis|Dynamic)' },
    @{ Name = 'G5d'; Pattern = '^TestS[tn]' },
    @{ Name = 'G5e'; Pattern = '^Test(?:Raw|S(?:$|[^chtn])|ScrollDynamic)' },
    @{ Name = 'G6a'; Pattern = '^TestTe'; Except = '^TestTextFocus' },
    @{ Name = 'G6b'; Pattern = '^Test(?:T(?:$|[^e])|TextFocus|ActText|ActPoint)' }
)

if (!$PSBoundParameters.ContainsKey('ThrottleLimit')) {
    $ThrottleLimit = $groups.Count
}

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
    foreach ($group in $groups) {
        $group.Tests = @()
    }
    foreach ($name in $names) {
        $matchingGroups = @($groups | Where-Object {
            $name -cmatch $_.Pattern -and (!$_.ContainsKey('Except') -or $name -cnotmatch $_.Except)
        })
        if ($matchingGroups.Count -eq 0) {
            $unmatched += $name
        } elseif ($matchingGroups.Count -gt 1) {
            $overlapping += "$name -> $($matchingGroups.Name -join ',')"
        } else {
            $matchingGroups[0].Tests += $name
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
        if ($group.Tests.Count -eq 0) {
            throw "$($group.Name) matches no test"
        }
        $expected += $group.Tests.Count
        if ($group.ContainsKey('Except')) {
            # Go's -run regex has no negative lookahead. Use the validated names.
            $group.RunPattern = '^(' + ($group.Tests -join '|') + ')$'
        } else {
            $group.RunPattern = $group.Pattern
        }
    }
    if ($expected -ne $names.Count) {
        throw "group union $expected does not equal listed tests $($names.Count)"
    }
    $collectTimings = $TimingReportPath -ne ''
    Write-Host ("engine tests: {0} top-level names, {1} disjoint groups, up to {2} concurrent, timeout {3}m" -f
        $names.Count, $groups.Count, ([Math]::Min($ThrottleLimit, $groups.Count)), $TimeoutMinutes)

    # 3. Run the groups concurrently in bounded batches. Each group is one
    # independent go test process with its own count and timeout.
    $results = @()
    for ($offset = 0; $offset -lt $groups.Count; $offset += $ThrottleLimit) {
        $batch = @($groups[$offset..([Math]::Min($offset + $ThrottleLimit, $groups.Count) - 1)])
        $jobs = @()
        foreach ($group in $batch) {
            $jobs += Start-Job -ScriptBlock {
                param($WorkDir, $Name, $Pattern, $Count, $Minutes, $CollectTimings)
                Set-Location $WorkDir
                $env:GOEXPERIMENT = 'jsonv2'
                $testArguments = @('test', './internal/engine', '-run', $Pattern, '-count=1', '-timeout', "${Minutes}m")
                if ($CollectTimings) {
                    $testArguments += '-v'
                }
                $watch = [System.Diagnostics.Stopwatch]::StartNew()
                $output = & go @testArguments 2>&1
                $code = $LASTEXITCODE
                $watch.Stop()
                [pscustomobject]@{
                    Name = $Name
                    Count = $Count
                    ExitCode = $code
                    Seconds = [Math]::Round($watch.Elapsed.TotalSeconds, 1)
                    Output = ($output -join [Environment]::NewLine)
                }
            } -ArgumentList $repoRoot, $group.Name, $group.RunPattern, $group.Tests.Count, $TimeoutMinutes, $collectTimings
        }
        foreach ($job in $jobs) {
            $results += Receive-Job -Job $job -Wait
            Remove-Job -Job $job
        }
    }

    # 4. Report every group and fail if any group failed.
    $failed = $false
    $timings = foreach ($result in $results | Sort-Object Name) {
        $status = if ($result.ExitCode -eq 0) { 'ok' } else { "FAIL($($result.ExitCode))" }
        Write-Host ("{0} {1} {2}s tests={3}" -f $result.Name, $status, $result.Seconds, $result.Count)
        if ($result.ExitCode -ne 0) {
            $failed = $true
            Write-Host $result.Output
        }
        if ($collectTimings) {
            foreach ($line in $result.Output -split '\r?\n') {
                if ($line -cmatch '^--- (PASS|FAIL|SKIP): (Test\w+) \(([0-9.]+)s\)$') {
                    [pscustomobject]@{
                        Group = $result.Name
                        Test = $Matches[2]
                        Status = $Matches[1]
                        Seconds = $Matches[3]
                    }
                }
            }
        }
    }
    if ($collectTimings) {
        $timings | Export-Csv -LiteralPath $TimingReportPath -NoTypeInformation
    }
    $wallClock.Stop()
    Write-Host ("engine wall time: {0}s" -f [Math]::Round($wallClock.Elapsed.TotalSeconds, 1))
    if ($failed) {
        exit 1
    }
    exit 0
}
finally {
    Pop-Location
}