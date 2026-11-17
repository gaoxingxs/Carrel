# Builds the Windows installer, installs it silently into a temporary folder,
# runs the installed app's native self-check, uninstalls it, and checks that
# nothing is left: files, the uninstall entry or the Start menu shortcut.
# The install is per user and needs no administrator.
$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
$previousGoFlags = $env:GOFLAGS
Push-Location -LiteralPath $repoRoot
try {
    $env:GOFLAGS = '-tags=mygo_nowebview'
    go tool mygo build
    if ($LASTEXITCODE -ne 0) { throw '构建失败' }
    $setup = Get-ChildItem 'dist\windows-amd64' -Filter '*-setup-*.exe' | Select-Object -First 1
    if (-not $setup) { throw '没有生成安装包' }
    $identifier = (Get-Content -Raw mygo.json | ConvertFrom-Json).identifier
    $uninstallKey = "HKCU:\Software\Microsoft\Windows\CurrentVersion\Uninstall\$identifier"
    $work = Join-Path ([IO.Path]::GetTempPath()) ('carrel-installer-' + (Get-Date -Format 'yyyyMMdd-HHmmss'))
    $dir = Join-Path $work 'installed'
    New-Item -ItemType Directory -Force -Path $work | Out-Null

    $p = Start-Process -FilePath $setup.FullName -ArgumentList @('/S', "/D=$dir") -PassThru -Wait
    if ($p.ExitCode -ne 0) { throw "安装退出码 $($p.ExitCode)" }
    foreach ($file in 'Carrel.exe', 'ghostty-vt.dll', 'Uninstall.exe') {
        if (-not (Test-Path (Join-Path $dir $file))) { throw "安装缺少 $file" }
    }
    if (-not (Test-Path $uninstallKey)) { throw '没有卸载登记' }

    $report = Join-Path $work 'smoke'
    $p = Start-Process -FilePath (Join-Path $dir 'Carrel.exe') -ArgumentList @('--data', ('"{0}"' -f (Join-Path $work 'data')), '--project', ('"{0}"' -f $repoRoot), '--smoke', ('"{0}"' -f $report)) -PassThru
    if (-not $p.WaitForExit(60000)) { $p.Kill(); throw '安装后的自检超时' }
    $smoke = Get-Content -Raw (Join-Path $report 'smoke.json') | ConvertFrom-Json
    if (-not $smoke.ptyRoundTrip -or $smoke.webview -or -not $smoke.visible) { throw '安装后的原生终端验证失败' }

    $p = Start-Process -FilePath (Join-Path $dir 'Uninstall.exe') -ArgumentList @('/S') -PassThru -Wait
    if ($p.ExitCode -ne 0) { throw "卸载退出码 $($p.ExitCode)" }
    # The uninstaller finishes from a copy of itself; give it a moment.
    for ($i = 0; $i -lt 50 -and (Test-Path $dir); $i++) { Start-Sleep -Milliseconds 200 }
    if (Test-Path $dir) { throw '卸载后仍有文件' }
    if (Test-Path $uninstallKey) { throw '卸载后仍有卸载登记' }
    $shortcuts = @(Get-ChildItem "$env:APPDATA\Microsoft\Windows\Start Menu\Programs" -Filter 'Carrel*.lnk' -ErrorAction SilentlyContinue)
    if ($shortcuts.Count -gt 0) { throw '卸载后仍有开始菜单快捷方式' }

    Remove-Item -Recurse -Force $work
    Write-Host ('安装包验证通过：' + $setup.Name + '，' + [math]::Round($setup.Length / 1MB, 1) + ' MB')
}
finally {
    $env:GOFLAGS = $previousGoFlags
    Pop-Location
}
