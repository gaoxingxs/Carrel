param(
    [string]$ProjectName = $(if ($env:CF_PAGES_PROJECT) { $env:CF_PAGES_PROJECT } else { "carrel-web" }),
    [string]$Branch = "main"
)

$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$WebSrcDir = Join-Path $RepoRoot "web"
$DistDir = Join-Path $WebSrcDir "dist"
if (-not (Test-Path (Join-Path $WebSrcDir "package.json"))) {
    throw "Modern web frontend directory not found: $WebSrcDir"
}

if (-not (Get-Command npm -ErrorAction SilentlyContinue)) {
    throw "npm is required (install Node.js 20+ first)."
}
if (-not (Get-Command npx -ErrorAction SilentlyContinue)) {
    throw "npx is required (install Node.js 20+ first)."
}

Write-Host "Building Carrel modern web workbench ($WebSrcDir)..." -ForegroundColor Cyan
Push-Location $WebSrcDir
try {
    if (-not (Test-Path (Join-Path $WebSrcDir "node_modules"))) {
        if (Test-Path (Join-Path $WebSrcDir "package-lock.json")) {
            npm ci
        } else {
            npm install
        }
        if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
    }
    npm run build
    if ($LASTEXITCODE -ne 0) { exit $LASTEXITCODE }
} finally {
    Pop-Location
}

if (-not (Test-Path (Join-Path $DistDir "index.html"))) {
    throw "Build output not found: $DistDir"
}

Write-Host "Deploying Carrel web workbench ($DistDir) to Cloudflare Pages project '$ProjectName'..." -ForegroundColor Cyan

$prevPref = $ErrorActionPreference
$ErrorActionPreference = "Continue"
npx --yes wrangler@latest pages project create $ProjectName --production-branch $Branch 2>$null | Out-Null
$global:LASTEXITCODE = 0
$ErrorActionPreference = $prevPref

npx --yes wrangler@latest pages deploy $DistDir --project-name $ProjectName --branch $Branch --commit-dirty=true
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host ""
Write-Host "Done! Set your Pages URL (e.g. https://$ProjectName.pages.dev) in Carrel -> Settings -> Device access -> Web shell URL." -ForegroundColor Green
