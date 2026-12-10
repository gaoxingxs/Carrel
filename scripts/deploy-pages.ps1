param(
    [string]$ProjectName = $(if ($env:CF_PAGES_PROJECT) { $env:CF_PAGES_PROJECT } else { "carrel-web" }),
    [string]$Branch = "main"
)

$ErrorActionPreference = "Stop"

$RepoRoot = Resolve-Path (Join-Path $PSScriptRoot "..")
$WebDir = Join-Path $RepoRoot "internal/remote/web"
if (-not (Test-Path (Join-Path $WebDir "index.html"))) {
    throw "Web assets directory not found: $WebDir"
}

if (-not (Get-Command npx -ErrorAction SilentlyContinue)) {
    throw "npx is required (install Node.js 18+ first)."
}

Write-Host "Deploying Carrel mobile web shell ($WebDir) to Cloudflare Pages project '$ProjectName'..." -ForegroundColor Cyan

$prevPref = $ErrorActionPreference
$ErrorActionPreference = "Continue"
npx --yes wrangler@latest pages project create $ProjectName --production-branch $Branch 2>$null | Out-Null
$global:LASTEXITCODE = 0
$ErrorActionPreference = $prevPref

npx --yes wrangler@latest pages deploy $WebDir --project-name $ProjectName --branch $Branch --commit-dirty=true
if ($LASTEXITCODE -ne 0) {
    exit $LASTEXITCODE
}

Write-Host ""
Write-Host "Done! Set your Pages URL (e.g. https://$ProjectName.pages.dev) in Carrel -> Settings -> Device access -> Web shell URL." -ForegroundColor Green
