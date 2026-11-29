# Proposal

## Why

Carrel needs an accessible daily Antigravity dashboard with accurate local call statistics and account quota observations. The existing transcript-only adapter lacks the complete metadata in Antigravity's conversation databases; quota retrieval must never cause Google requests.

## What Changes

- Add an animated native dashboard below a distinct gauge button immediately left of the open-in-file-manager control, respecting reduced motion.
- Read desktop and CLI conversation databases, deduplicate calls, and show a default daily ledger with estimated cost/calls/tokens/cache-hit metrics, 7/30/all model-stacked cost trends, totals and daily average. Add call/session/model drilldowns, source/model/session/cache-miss filters, complete accounting/timing columns and hourly/daily per-model speed summaries.
- Bundle a dated offline reference price snapshot with local-price overrides; mark unknown/partial prices and heuristic cache-miss overhead.
- Passively observe the validated Windows CLI quota cache, retain observation history, and show freshness, resets and measured daily changes.
- Introduce capability-based provider and platform boundaries; only Antigravity is implemented. Unsupported versions/platform permissions report unavailable without network fallback.
- Preserve existing multi-agent usage functionality, user pricing and data-directory behavior.

## Capabilities

### New Capabilities
- `daily-agent-usage`: Native daily call statistics and passive quota observation with provider extensibility.

### Modified Capabilities
None.

## Impact

`internal/usage`, new passive quota/provider packages, `internal/desktop`, translations, usage documentation and tests. Reuses the existing SQLite and native UI dependencies. No requests to Google or local quota RPCs, no process writes, agent launches, dependency upgrades, commits or deployment.
