# Package an existing MyGo Windows build; compilation happens only once in CI.
[CmdletBinding()]
param(
    [string]$BuildDir = 'dist/windows-amd64',
    [string]$OutputDir = 'dist/release'
)

$ErrorActionPreference = 'Stop'
$repoRoot = Split-Path -Parent $PSScriptRoot
Push-Location -LiteralPath $repoRoot
try {
    $config = Get-Content -LiteralPath mygo.json -Raw | ConvertFrom-Json
    $version = $config.version
    if ($version -cnotmatch '^(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-(alpha|beta|rc)\.[1-9][0-9]*)?$') {
        throw 'Unsupported release version in mygo.json.'
    }
    $buildRoot = (Resolve-Path -LiteralPath $BuildDir).Path
    $exe = Get-Item -LiteralPath (Join-Path $buildRoot 'Carrel.exe')
    if ($exe.VersionInfo.ProductVersion -cne $version) { throw 'Built app version does not match mygo.json.' }
    $setupName = "carrel-setup-$version-amd64.exe"
    $setup = Get-Item -LiteralPath (Join-Path $buildRoot $setupName)
    if ($setup.Length -eq 0) { throw 'Empty installer.' }
    $relayName = "carrel-relay-$version-windows-amd64.exe"
    $relay = Get-Item -LiteralPath (Join-Path $buildRoot $relayName)
    if ($relay.Length -eq 0) { throw 'Empty carrel-relay binary.' }

    # Use MyGo's inventory, so the ZIP includes all runtime resources, but never
    # an installer, build bookkeeping, or stale files from another build.
    $inventory = @(Get-Content -LiteralPath (Join-Path $buildRoot '.mygo-files'))
    foreach ($required in 'Carrel.exe', 'ghostty-vt.dll', 'icon.png', 'third-party') {
        if ($inventory -cnotcontains $required) { throw "Missing runtime resource: $required" }
    }
    foreach ($entry in $inventory) {
        $source = [IO.Path]::GetFullPath((Join-Path $buildRoot $entry))
        if (-not $source.StartsWith($buildRoot + [IO.Path]::DirectorySeparatorChar, [StringComparison]::OrdinalIgnoreCase) -or
            $entry -eq '.mygo-files' -or $entry -like '*-setup-*.exe') {
            throw "Invalid runtime inventory entry: $entry"
        }
        if (-not (Test-Path -LiteralPath $source)) { throw "Missing runtime file: $entry" }
    }
    if (Test-Path -LiteralPath $OutputDir) { throw 'Output directory already exists; select a new -OutputDir.' }
    $output = (New-Item -ItemType Directory -Path $OutputDir).FullName
    $portable = (New-Item -ItemType Directory -Path (Join-Path $output 'portable')).FullName
    foreach ($entry in $inventory) {
        $destination = Join-Path $portable $entry
        New-Item -ItemType Directory -Force -Path (Split-Path -Parent $destination) | Out-Null
        Copy-Item -LiteralPath (Join-Path $buildRoot $entry) -Destination $destination -Recurse
    }
    foreach ($notice in 'NOTICE', 'THIRD_PARTY_NOTICES.md') {
        Copy-Item -LiteralPath $notice -Destination $portable
    }
    $zipPath = Join-Path $output "Carrel-$version-windows-amd64.zip"
    Add-Type -AssemblyName System.IO.Compression.FileSystem
    [IO.Compression.ZipFile]::CreateFromDirectory($portable, $zipPath, [IO.Compression.CompressionLevel]::Optimal, $false)
    Copy-Item -LiteralPath $setup.FullName -Destination (Join-Path $output $setupName)
    Copy-Item -LiteralPath $relay.FullName -Destination (Join-Path $output $relayName)

    # Verify every archived file by digest, including the native terminal DLL.
    $archive = [IO.Compression.ZipFile]::OpenRead($zipPath)
    try {
        $files = @(Get-ChildItem -LiteralPath $portable -Recurse -File)
        $entries = @($archive.Entries | Where-Object { $_.Name })
        if ($entries.Count -ne $files.Count) { throw 'ZIP file count mismatch.' }
        foreach ($file in $files) {
            $relative = $file.FullName.Substring($portable.Length + 1).Replace('\', '/')
            $entry = $archive.GetEntry($relative)
            if (-not $entry) { throw "ZIP missing $relative" }
            $stream = $entry.Open()
            $sha = [Security.Cryptography.SHA256]::Create()
            try { $actual = [BitConverter]::ToString($sha.ComputeHash($stream)).Replace('-', '') }
            finally { $sha.Dispose(); $stream.Dispose() }
            if ($actual -ne (Get-FileHash -LiteralPath $file.FullName -Algorithm SHA256).Hash) {
                throw "ZIP content mismatch: $relative"
            }
        }
    }
    finally { $archive.Dispose() }

    $assets = @(Get-Item -LiteralPath (Join-Path $output $setupName), $zipPath, (Join-Path $output $relayName))
    $sums = @($assets | ForEach-Object {
        '{0}  {1}' -f (Get-FileHash -LiteralPath $_.FullName -Algorithm SHA256).Hash.ToLowerInvariant(), $_.Name
    })
    [IO.File]::WriteAllText((Join-Path $output 'SHA256SUMS.txt'), ($sums -join "`n") + "`n", [Text.UTF8Encoding]::new($false))
    $metrics = @($exe) + $assets | Select-Object Name, Length
    $metrics | ConvertTo-Json | Set-Content -LiteralPath (Join-Path $output 'sizes.json') -Encoding utf8
    $metrics | Format-Table
    if ($env:GITHUB_STEP_SUMMARY) {
        '### Release sizes' >> $env:GITHUB_STEP_SUMMARY
        '| File | Bytes |' >> $env:GITHUB_STEP_SUMMARY
        '| --- | ---: |' >> $env:GITHUB_STEP_SUMMARY
        $metrics | ForEach-Object { '| {0} | {1} |' -f $_.Name, $_.Length } >> $env:GITHUB_STEP_SUMMARY
    }
}
finally { Pop-Location }
