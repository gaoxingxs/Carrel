# Roadmap

Goal: a public release. Windows first; the code stays compatible with macOS. herdr-core is optional and offered when missing.

## Performance budget

| Measure | Budget |
| --- | --- |
| Launch to interactive window | ≤ 1 s, shell startup excluded |
| Idle | 0% CPU, no frame requests, no disk writes |
| Working set, one terminal | ≤ 80 MB, child processes excluded (measured 89 MB here; see below) |
| Redraw, 1000 sessions | ≤ 2 ms |
| Typing latency vs. a bare ConPTY | ≤ +5 ms |

## 1. Rock-solid

Measured 2026-11-11 on the development machine: redraw with 1000 sessions 0.51–0.56 ms and 7.6 KB per frame (was 1.6–1.9 ms and 1 MB); idle CPU 0 with no terminal open; working set 89 MB with one terminal (Go heap 19 MB; the rest is the native window, GPU and fonts) and 103 MB with this user's real transcript catalog. The CI workflow is written but has not run yet.

- [x] Root paths compared in canonical form (8.3 short names, symlinks)
- [x] A corrupt `workspace.json` is set aside; the app still opens
- [x] Sessions whose provider transcript is gone leave the list; their snapshots are deleted
- [x] Orphaned snapshots and runtime files are removed at startup
- [x] Saves coalesced; nothing written while idle or during a split drag
- [x] File-watch refresh has a maximum wait under continuous writes
- [x] Catalog rereads only what changed in an active transcript
- [x] `--project` passed to an already-running instance opens that project
- [x] Typing no longer reorders the session list
- [x] Platform fonts, shortcuts and path comparison for macOS; cross-vetted for macOS
- [x] Ctrl+C reaches local terminals
- [x] Sidebar redraw without per-session allocations
- [ ] CI green on Windows and macOS (workflow written, not yet run)
- [ ] Working set within budget: profile the native baseline and the catalog's share

## 2. Agent workflow

OSC 7501 reaches herdr-core through Windows ConPTY, and the core answers the capability query, so Claude Code reports its states there. A local terminal cannot answer that query (MyGo exposes no OSC 7501), so local agents show only bells and desktop notifications.

- [x] Agent status: working, blocked, done (OSC 7501 via herdr-core; OSC 9/777 and bell locally)
- [x] Notification and badge when a background agent needs input or finishes
- [x] Review an agent's changes from its session
- [x] Several agents side by side

## 3. Polish, UX and interaction

- [x] First run: add a project, detect installed CLIs, offer herdr-core
- [x] Command palette and keyboard-first navigation (tabs, sessions, panels)
- [x] Settings page: font, theme, shell, agent defaults, terminal backend
- [x] Light and dark themes
- [x] Every empty, loading and error state designed

## 4. Release

- [ ] Versioning and changelog
- [ ] Installer, code signing
- [ ] Auto-update
- [ ] Release CI
- [ ] Opt-in crash reports
