# Roadmap

Goal: a public release. Windows first; the code stays compatible with macOS. herdr-core is optional and offered when missing.

## Performance budget

| Measure | Budget |
| --- | --- |
| Launch to interactive window | ≤ 1 s, shell startup excluded |
| Idle | 0% CPU, no frame requests, no disk writes |
| Go runtime memory, one terminal | ≤ 40 MB (`goSysBytes` in the smoke report) |
| Working set, one terminal | Recorded per machine; it is mostly the GPU driver |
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
- [x] Memory profiled: the working set budget replaced by what the app controls

Memory, 2026-11-11, Intel integrated graphics: working set 96 MB with one terminal. Go's runtime holds 34 MB, of which about 6 MB is live (glyph atlas, GPU command buffers, UI nodes, file watches); the rest of the working set is the Intel graphics driver (igc64.dll, igd10um64xe.dll) and system libraries that MyGo's GPU rendering loads. GOGC=50 and GOMEMLIMIT=32MiB left the working set unchanged and GOGC=50 cost 55% more CPU, so the runtime keeps its defaults. The smoke test now reports Go's share and writes `heap.pprof`.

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
- [x] Installer: per-user NSIS (5.2 MB), checked by `scripts/verify-installer.ps1`: install, run, uninstall, nothing left
- [ ] Publisher and license in `mygo.json`
- [ ] Code signing: Windows certificate; Apple Developer ID and notarization for macOS
- [ ] Auto-update
- [ ] Release CI
- [ ] Opt-in crash reports
