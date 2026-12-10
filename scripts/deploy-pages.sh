#!/usr/bin/env bash
set -euo pipefail

PROJECT_NAME="${1:-${CF_PAGES_PROJECT:-carrel-web}}"
BRANCH="${CF_PAGES_BRANCH:-main}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
WEB_SRC_DIR="$REPO_ROOT/web"
DIST_DIR="$WEB_SRC_DIR/dist"

if [[ ! -f "$WEB_SRC_DIR/package.json" ]]; then
  echo "Modern web frontend directory not found: $WEB_SRC_DIR" >&2
  exit 1
fi

if ! command -v npm >/dev/null 2>&1 || ! command -v npx >/dev/null 2>&1; then
  echo "npm and npx are required (install Node.js 20+ first)." >&2
  exit 1
fi

echo "Building Carrel modern web workbench ($WEB_SRC_DIR)..."
(
  cd "$WEB_SRC_DIR"
  if [[ ! -d node_modules ]]; then
    if [[ -f package-lock.json ]]; then
      npm ci
    else
      npm install
    fi
  fi
  npm run build
)

if [[ ! -f "$DIST_DIR/index.html" ]]; then
  echo "Build output not found: $DIST_DIR" >&2
  exit 1
fi

echo "Deploying Carrel web workbench ($DIST_DIR) to Cloudflare Pages project '$PROJECT_NAME'..."
npx --yes wrangler@latest pages project create "$PROJECT_NAME" --production-branch "$BRANCH" >/dev/null 2>&1 || true
npx --yes wrangler@latest pages deploy "$DIST_DIR" --project-name "$PROJECT_NAME" --branch "$BRANCH" --commit-dirty=true

echo ""
echo "Done! Set your Pages URL (e.g. https://$PROJECT_NAME.pages.dev) in Carrel -> Settings -> Device access -> Web shell URL."
