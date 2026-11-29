## Purpose

Provide a native daily agent usage dashboard using local accounting records and passive quota observations without initiating provider requests.

## ADDED Requirements

### Requirement: Anchored native dashboard
Carrel SHALL place a distinct dashboard icon immediately before the file-manager opener and open a native dashboard below it. It SHALL animate entering and exiting, honor reduced motion, dismiss on outside click or Escape and remain usable in compact windows.

#### Scenario: Open and dismiss
- **WHEN** the user clicks the usage button
- **THEN** a right-aligned panel opens below the button, and Escape or an outside click closes it.

#### Scenario: Distinct icon and motion
- **WHEN** the panel opens or closes
- **THEN** it animates from its anchor, with a title-bar icon different from the sidebar usage icon; reduced-motion preferences suppress the movement.

### Requirement: Reference dashboard accounting workflow
The default page SHALL show estimated cost, calls, tokens and cache hit rate, selectable 7/30/all history (up to 400 days), model-colored cost trends, daily ledger and period totals. A day SHALL open detailed calls with model/source/conversation and cache-miss filters. Session/model summaries SHALL drill into calls. A speed page SHALL show per-model hourly/daily medians and sample counts. Quota SHALL not dominate the default page.

#### Scenario: Historical day drilldown
- **WHEN** a daily ledger row is selected
- **THEN** the panel shows that day's calls, accounting columns and timing, and allows filtering and returning to the ledger.

#### Scenario: Local estimate pricing
- **WHEN** a model matches the bundled reference price snapshot or an explicit user price
- **THEN** the panel shows the estimated cost and pricing provenance, with user prices taking priority and unknown models remaining unpriced.

### Requirement: Accurate local accounting
The dashboard SHALL read Antigravity desktop and CLI metadata locally, deduplicate requests, prefer database accounting over transcripts for a session, attribute calls to their own timestamps and allow source and date selection. It SHALL show tokens, calls, sessions, models, daily trends, call details and available generation timing. Unknown prices SHALL remain unknown.

#### Scenario: Duplicate calls spanning midnight
- **WHEN** a request occurs in copied databases and a later request occurs after midnight
- **THEN** each request is counted once on its own local calendar date.

#### Scenario: Busy or malformed source
- **WHEN** a source is busy, malformed or inaccessible
- **THEN** the last valid statistics remain available with an indication of incomplete data.

### Requirement: Passive quota only
Quota observations MUST NOT initiate network requests, localhost quota RPCs, agent tasks, process writes or security setting changes. Validated cache snapshots SHALL expose remaining five-hour and weekly quota, reset timestamps when present, and cache freshness. Unknown binaries or denied access SHALL report unavailable.

#### Scenario: Unsupported quota reader
- **WHEN** the process binary or platform cannot be read safely
- **THEN** quota is unavailable while local accounting remains functional, without a network fallback.

### Requirement: Honest observation history
Quota history SHALL retain bounded local observations and show measured daily changes separately from token usage. It SHALL distinguish baseline observations, reset periods and gaps, and MUST NOT claim complete historical usage or merge unverified account identities.

#### Scenario: First observation and identity change
- **WHEN** there is no verified earlier observation in the same identity scope
- **THEN** the observation establishes a baseline rather than reporting past usage.

### Requirement: Bounded background work and extensibility
Provider capabilities SHALL keep unsupported agents extensible without implementing them. File and process reads SHALL run off the UI thread with cancellation, cached unchanged files and bounded process scans. Warm quota reads SHALL reuse located addresses. Closing the dashboard SHALL stop its polling.

#### Scenario: Hidden dashboard
- **WHEN** the dashboard closes
- **THEN** its work is cancelled and no further dashboard polling occurs until reopened.
