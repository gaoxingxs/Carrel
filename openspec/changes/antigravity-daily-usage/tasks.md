# Tasks

## 1. Local accounting

- [x] 1.1 Extend Antigravity accounting with bounded SQLite/protobuf reads, DB precedence, request deduplication, source/timing metadata and caching; verify fixtures for midnight, duplicates, malformed data and changed WAL.
- [x] 1.2 Add the extensible daily provider/report interface, source/day filtering, trends and timing summaries; verify report tests and document accounting semantics.

## 2. Passive quota

- [x] 2.1 Implement validated Windows read-only cache observation and unavailable platform adapters; verify memory fixtures, cancellation, binary gating and a local live read without network calls.
- [x] 2.2 Persist bounded process-scoped observations and reset-aware measured daily changes; verify baseline, jitter, resets, gaps, isolation and persistence tests and document limitations/performance.

## 3. Native dashboard

- [x] 3.1 Implement title-bar anchor, native dashboard, filters/details/quota/freshness and translations with cancellable background work; verify ui.NewTester interaction, positioning and lifecycle tests.
- [x] 3.2 Run integration tests/builds, inspect native Windows rendering and shutdown, validate OpenSpec and record supported-platform and performance evidence.

Full-suite limitation: the broad test runner did not return after its test subprocesses exited. It was stopped; this run is not claimed to pass. Feature-focused tests, current translation coverage, vet, builds and native smoke passed. See VERIFICATION.md and artifacts/daily-usage/tests.jsonl.

## 4. User-requested reference alignment

- [x] 4.1 Add dated offline reference pricing, period ledger/stacked trends, cache-miss estimates, detailed filters and model/hour/day timing summaries; verify aggregation/pricing/filter fixtures and document source/limitations.
- [x] 4.2 Rebuild native panel around ledger/calls/speed/quota navigation, distinct title-bar gauge and enter/exit animation; verify drilldown, filters, motion, compact/dark/light rendering with ui.NewTester.
- [x] 4.3 Build and inspect the corrected native Windows panel, run focused regression/static/OpenSpec checks and record validation evidence.
