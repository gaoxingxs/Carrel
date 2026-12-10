#!/usr/bin/env bash
set -euo pipefail

PROJECT_NAME="${1:-${CF_PAGES_PROJECT:-carrel-web}}"
BRANCH="${CF_PAGES_BRANCH:-main}"

SCRIPT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
REPO_ROOT="$(cd "$SCRIPT_DIR/.." && pwd)"
WEB_DIR="$REPO_ROOT/internal/remote/web"

if [[ ! -f "$WEB_DIR/index.html" ]]; then
  echo "Web assets directory not found: $WEB_DIR" >&2
  exit 1
fi

if ! command -v npx >/dev/null 2>&1; then
  echo "npx is required (install Node.js 18+ first)." >&2
  exit 1
fi

echo "Deploying Carrel mobile web shell ($WEB_DIR) to Cloudflare Pages project '$PROJECT_NAME'..."
npx --yes wrangler@latest pages project create "$PROJECT_NAME" --production-branch "$BRANCH" >/dev/null 2>&1 || true
npx --yes wrangler@latest pages deploy "$WEB_DIR" --project-name "$PROJECT_NAME" --branch "$BRANCH" --commit-dirty=true

echo ""
echo "Done! Set your Pages URL (e.g. https://$PROJECT_NAME.pages.dev) in Carrel -> Settings -> Device access -> Web shell URL."
