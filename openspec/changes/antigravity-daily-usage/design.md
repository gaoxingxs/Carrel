# Design

## Context

See proposal.md. Carrel already has an incremental local usage index, user pricing, SQLite and MyGo native overlays. Antigravity stores protobuf accounting metadata in conversation SQLite databases. Calling even a local quota RPC can trigger Google requests, so it is excluded.

## Goals / Non-Goals

Reuse the accounting/index infrastructure and preserve the existing usage page. Do not read prompt/reply columns, make network calls, launch agents, alter permissions, upgrade dependencies or implement other providers. Cross-platform local accounting is supported; passive quota initially supports only the validated Windows amd64 CLI binary.

## Decisions

- Extend usage events with source and timing metadata; add bounded protobuf parsing and read-only SQLite transactions. Fingerprint DB plus WAL, retain previous data on errors, and suppress transcript accounting only when valid database accounting exists. Deduplicate request IDs globally; use session and metadata identity when IDs are absent.
- Add a capability-oriented daily provider boundary. Use an Antigravity-only index in the popup so opening it does not scan other providers. Compute reports in its background worker, with exact user prices taking priority over a dated, explicitly estimated offline reference-price snapshot.
- Use a MyGo overlay attached below a distinct gauge button, with outside dismissal, Escape handling, scrolling and compact sizing. The overlay's outer element owns enter/exit motion so its newly mounted children animate together. Default to the ledger with four metrics, 7/30/all model-stacked cost history, daily rows and totals. Dedicated calls/speed/quota pages provide drilldown, filtering and robust timing summaries.
- Put passive quota reading behind platform build tags and a read-only memory interface. Gate Windows offsets by exact executable SHA-256 and architecture; verify ASLR base, cache shape, lengths, fractions, timestamps, process start identity and a consistent cache entry. Bound cold scanning to 256 MiB and 20 seconds; cache location per process and avoid repeated failed scans. Poll at most once per 30 seconds while open. No HTTP client or RPC path exists in this component.
- Persist bounded observations atomically in Carrel's data directory. Account identity was not proven in exploration, so the first implementation conservatively scopes observations to a process generation, explicitly labelled as an observation interval rather than account history. Never combine process generations or claim all-day consumption; keep reset periods separate, use net changes rather than summing every downward fluctuation, and expose gaps/baselines. Account changes cannot be reliably detected from quota alone; document this limitation and do not label this as verified account consumption.

## Risks / Trade-offs

- Private binary layouts can change → exact hash allowlist, strict bounded validation and unavailable states.
- CLI cache can remain stale → show cached-at and observed-at separately; never refresh it.
- macOS/Linux process access and layouts differ → portable local DB statistics, explicit unavailable passive quota adapters until independently validated.
- Quota identity cannot currently be bound to an account → process-scoped observed changes only; no cross-process aggregation or reconstructed history.
- Cold process discovery is more expensive than warm snapshots → lazy background work, cached addresses, cancellation, polling only while visible and documented measured costs.
- Source DB can change during reading → read-only snapshot transaction and retry on a subsequent scan; no partial cache replacement.

## Migration Plan

Additive data structures and versioned cache invalidate only disposable accounting caches. Store quota observations under the configured Carrel data directory. Removing the feature requires no source-data migration and leaves all provider files untouched.

## Reference alignment correction

The user identified missing reference-panel workflows. Make the ledger the default page: four metrics, 7/30/all history, model-stacked cost chart, daily rows, totals/average; move quota to its own tab. Calls have full accounting/timing columns, model/source/session and cache-miss filters with session/model drilldowns. Speed has hourly and daily per-model summaries and curves, excluding undersampled points. Embed the reference project's dated price data offline, preserve its date boundaries and documented aliases, label estimates, and prioritize explicit local prices. Cache-miss overhead is heuristic and does not claim user/agent pause distinctions unavailable from accounting metadata. Quota projections requiring a verified account remain unavailable under the existing passive-data contract. Native theme settings remain Carrel's own. Use a distinct gauge SVG and MyGo overlay enter/exit transitions; keep draw callbacks independent of frame-owned elements so exit copies are safe.
