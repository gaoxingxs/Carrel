$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$previousGoFlags = $env:GOFLAGS
$previousSmokeChat = $env:CARREL_SMOKE_CHAT
Push-Location -LiteralPath $repoRoot
try {
    $env:GOFLAGS = '-tags=mygo_nowebview'
    go tool mygo build -skip-installer
    if ($LASTEXITCODE -ne 0) { throw '构建失败' }
    $env:MYGO_GHOSTTY_VT = (Resolve-Path -LiteralPath 'dist\windows-amd64\ghostty-vt.dll').Path
    $env:CARREL_TEST_CLI = '1'
    $env:CARREL_SMOKE_CHAT = '1'
    go test ./... -count=1 -timeout=20m
    if ($LASTEXITCODE -ne 0) { throw '测试失败' }
    go vet ./...
    if ($LASTEXITCODE -ne 0) { throw '静态检查失败' }
    $runName = Get-Date -Format 'yyyyMMdd-HHmmss'
    $reportDir = Join-Path $repoRoot 'artifacts\verification'
    $dataDir = Join-Path $repoRoot ('artifacts\verification-data-' + $runName)
    New-Item -ItemType Directory -Force -Path $reportDir | Out-Null
    $exe = Join-Path $repoRoot 'dist\windows-amd64\Carrel.exe'
    $argsForApp = @('--data', ('"{0}"' -f $dataDir), '--project', ('"{0}"' -f $repoRoot), '--smoke', ('"{0}"' -f $reportDir))
    $process = Start-Process -FilePath $exe -ArgumentList $argsForApp -WindowStyle Hidden -PassThru -RedirectStandardError (Join-Path $reportDir 'stderr.log')
    $clock = [Diagnostics.Stopwatch]::StartNew()
    $samples = @()
    $timeoutSeconds = if ($env:CARREL_SMOKE_USAGE -eq '1') { 90 } else { 30 }
    while (-not $process.HasExited -and $clock.Elapsed.TotalSeconds -lt $timeoutSeconds) {
        Start-Sleep -Milliseconds 500
        $process.Refresh()
        if (-not $process.HasExited) {
            $samples += [PSCustomObject]@{
                milliseconds = $clock.ElapsedMilliseconds
                workingSetBytes = $process.WorkingSet64
                privateBytes = $process.PrivateMemorySize64
                cpuSeconds = $process.TotalProcessorTime.TotalSeconds
            }
        }
    }
    if (-not $process.HasExited) {
        $process.CloseMainWindow() | Out-Null
        if (-not $process.WaitForExit(5000)) { $process.Kill() }
        throw '原生自检超时'
    }
    $samples | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $reportDir 'performance.json') -Encoding utf8
    $report = Get-Content -LiteralPath (Join-Path $reportDir 'smoke.json') -Raw | ConvertFrom-Json
    if (-not $report.ptyRoundTrip -or $report.webview -or -not $report.visible -or -not $report.chatAnchorsAndTerminal) { throw '原生终端或 Chat 验证失败' }
    if ($env:CARREL_SMOKE_USAGE -eq '1') {
        $usage = Get-Content -LiteralPath (Join-Path $reportDir 'usage-smoke.json') -Raw | ConvertFrom-Json
        if (-not $usage.loaded -or $usage.sources -ne 6) { throw '本地用量验证失败' }
        $usage
    }
    $report
    Write-Host ('验证通过：' + $reportDir)
}
finally {
    $env:GOFLAGS = $previousGoFlags
    $env:CARREL_SMOKE_CHAT = $previousSmokeChat
    Pop-Location
}
