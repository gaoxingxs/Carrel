# Antigravity daily usage

The title-bar dashboard reads local desktop and CLI conversation databases under
`$ANTIGRAVITY_GEMINI_DIR/{antigravity,antigravity-cli}/conversations` (default
`~/.gemini`). Only `steps.metadata` and `gen_metadata.data` are read. Each call
uses its referenced step timestamp, with execution-start fallback, and is grouped
in the local calendar day. Request IDs deduplicate copies across both sources;
source filters can each show a shared request, while All counts it once. Valid
database accounting replaces transcript accounting for that CLI session.

SQLite handles are read-only, have a 200 ms busy timeout, and close after each
bounded transaction. A DB/WAL fingerprint avoids unchanged reads. Invalid or busy
updates preserve the last valid snapshot and surface an incomplete-data notice.
Output includes reasoning; reasoning is never added twice. Speed includes time
to first token plus streaming time, excludes output below 100 tokens and duration
below 0.3 seconds, and reports median/quartiles. Missing timing is not zero speed.
Prices use the offline agy-zh-pack snapshot dated 2026-11-22; exact local
`usage/prices.json` overrides take priority. The snapshot's dated tiers switch
at midnight Pacific time, independently of the local accounting day. Explicit
Orchestrator / flash-worker aliases follow the reference; unknown model versions
remain unpriced. These are reference estimates, not verified current prices or
subscription charges. No price lookup or update request is made.

The provider interface exposes accounting, timing and passive-quota capabilities.
Only Antigravity is implemented for this dashboard; the existing multi-agent
usage page remains available.

Accounting field mappings, pricing data and dashboard workflows were informed by
agy-zh-pack, copyright 2026 ncdeng, MIT licensed; see THIRD_PARTY_NOTICES.md.

## Dashboard workflows

- The distinct gauge icon opens an anchored native panel with 180 ms entry and
  130 ms exit. Reduced motion removes travel. Escape/outside clicks dismiss it.
  Width is capped at 600 DIPs; compact metrics and wrapping controls keep the
  popup narrow, while wide accounting tables scroll horizontally.
- Daily ledger is the default: today's estimated cost, calls, tokens and cache
  hit; 7 / 30 / all history (maximum 400 calendar days); model-stacked cost bars,
  hover breakdowns, totals / daily average, and paginated daily rows. Above 62
  days, bars represent seven-day bins; their click opens the bin's first day.
- Rows open that day's calls. Source, model, session and suspected cache-miss
  filters compose. Model/session groups drill into calls. Totals cover the whole
  selection, independently of the eight-row pagination. Wide tables scroll
  horizontally and expose input/output/cache read/cache write, cost, cache hit,
  speed, first-token and total time. Calls costing at least $0.50 are highlighted.
- Cache hit is cache-read / (fresh input + cache-read + cache-write), consistently
  using Carrel's disjoint prompt buckets. A suspected miss compares consecutive
  prompts of at least 20k tokens in the same session/model. At least 20k missing
  cached tokens is the threshold. Cost overhead uses input (or cache-write)
  minus cache-read rates. Unknown rates remain unknown, and partial pricing is
  marked with an asterisk. Reasons such as a long pause or context reduction are
  accounting heuristics, not evidence of actual server cache behavior.
- Speed shows hourly medians for the last 24 hours / today, 30 daily medians,
  and last-hour / today / previous-seven-day / 30-day comparisons for the top
  five models by valid samples. Daily baselines use the median of daily medians,
  not a traffic-weighted average. Curves require at least three samples per
  point; hourly gaps over two hours and daily gaps remain disconnected. Display
  model names preserve thinking variants when recorded in the source.
- Quota is a separate page. Daily ledger quota columns use the selected process
  scope's observed weekly changes; they do not sum processes. The quota page
  selects the scope and displays freshness, five-hour / weekly resets and gaps.

Reference features requiring verified account identity (whole-account cost /
quota projection, cap and exhaustion forecasts) are deliberately unavailable.
Carrel's native theme controls replace the reference's injected statusbar theme
controls. Neither quota nor pricing uses the reference project's network paths.

## Passive quota and platform support

No provider HTTP requests or localhost quota RPCs are made. Windows amd64 can
read the already-running CLI 1.5.18 cache using PROCESS_QUERY_INFORMATION and
PROCESS_VM_READ. The executable SHA-256 must be
`a3c1da45993afff85849d15c0c0bdfef1eed8d048489f9c03f046ec3f8d3221d`.
The loaded PE header, cache type and pointer ranges are checked as well. Unknown
builds report unavailable. A cold scan is bounded by 256 MiB and 20 seconds;
failures wait five minutes before locating again. Located addresses are reused.
The dashboard polls at most once per 30 seconds while visible and focused.

macOS and Linux support local database accounting. Passive quota returns
unsupported there until their binary layouts and process permissions are
independently validated; Carrel never changes ptrace settings, SIP, signatures
or entitlements. Windows arm64 also returns unsupported.

Snapshots display cache time separately from observation time. Reading a cache
does not refresh it. Observations persist atomically under Carrel's configured
data directory, limited to 90 days / 12,000 snapshots. Identity is a hashed PID
and process creation time, **not a verified account**; multiple processes stay
separate. Account switching inside one process cannot be detected reliably.
Daily changes therefore mean observed movement in this CLI process, not actual
account consumption. No history before the first sample is reconstructed.
Same-reset segments use net change, with one-hour reset tolerance; old/new/old
backtracking does not sum jitter. Gaps over ten minutes establish new baselines.
No change is allocated across midnight or a gap. Values use cache timestamps.
Saved process snapshots remain selectable for their observed day after the CLI
exits; they are labelled as saved snapshots. Only the latest 16 process scopes
are presented at once, and scopes are never added together.

Windows local validation (2026-11-27, i7-1165G7): Go observer cold 304 ms, warm
11.6 ms including process discovery; four quota buckets read from PID 29304.
These are single integration measurements, not a cross-machine guarantee.

Local accounting validation read 15 source files / 153 calls with no diagnostics.
An unchanged warm scan took 36–37 ms and read zero source content. The native
original dashboard frame benchmark measured 0.58 ms/frame before the reference
alignment redesign; corrected-panel measurements are recorded in VERIFICATION.md.
Idle closed dashboards perform no polling. UI details and ledger rows are
paginated at eight rows to bound per-frame work. Reports, speed buckets, prices
and quota history calculations run in the background worker.
