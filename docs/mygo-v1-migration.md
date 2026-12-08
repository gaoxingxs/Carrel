# MyGo 1.0 migration

## Target and sources (2026-12-08)

The starting dependency is `github.com/egoist/mygo v0.11.1`. The latest
available version checked with `go list -m -versions` is `v1.0.0-beta.6`.
The migration target is explicitly pinned to beta.6; Go's `@latest` can
prefer the older stable 0.x release over a prerelease.

Reviewed official sources:

- [Migration guide](https://mygo.run/zh/docs/ui/migration)
- [beta.1](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.1)
- [beta.2](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.2) and its
  [two commits](https://github.com/egoist/mygo/compare/v1.0.0-beta.1...v1.0.0-beta.2)
- [beta.4](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.4)
- [beta.5](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.5)
- [beta.6](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.6)

The module proxy lists beta.3, but its GitHub release page returns 404.
The published beta.4 notes compare beta.2 through beta.4 and cover this
interval. No separate beta.3 release notes were available.

## Compatibility assessment before implementation

| Change | Affected Carrel code | Adaptation and verification |
| --- | --- | --- |
| beta.1: retained views and signals replace per-frame construction | `internal/desktop/view.go`, `app.go`, all desktop view functions, `tools/icon` | Separate state maintenance from view construction; post background results onto the UI thread; bind changing properties and keep controls mounted. Verify updates while minimized as well as interactive updates. |
| beta.1: `Invalidate` only repaints | `App.post`, lifecycle and native smoke callbacks | Publish reactive state in a handler; repaint alone must not be relied on to update text or children. |
| beta.1: style attributes and event callbacks | shared design helpers, view styles, hover/press polling | Use `style` attributes and event handlers; preserve hover, disabled, selected and focus appearances. |
| beta.1: signal-bound inputs, splits and overlays | forms, chat composer, settings, popovers, workspace splits | Maintain input signals for the lifetime of the component, with explicit model updates; verify focus, selection, IME, dismissal and saving. |
| beta.1: keyed collections and scroll state | sidebar, search, tasks, chat history, file trees | Preserve stable row identity, virtualization, scroll anchoring and follow-end behavior. |
| beta.1: local state, animation, drawing and geometry | `motion.go`, `imageview.go`, `chat_media.go`, charts, icon tools | Component-owned state and cleanup; explicit animation bindings; read geometry after layout; repaint custom drawing when its inputs change. |
| beta.1: editor fields require `Refresh()` | `editor.go`, `chat_diff.go`, chat/device views | Refresh after changing options; retain the editor and its buffer; test edits, selection and diff expansion. |
| beta.1: Markdown streams and options | chat and device conversation rendering | Keep a single reactive stream through completion; configure options before mounting blocks; preserve path-link callbacks and code colors. |
| beta.1: terminal keys precede window shortcuts | `split.go`, `device_terminal.go` | Route application shortcuts before terminal consumption; retain real native terminal input, selection and process behavior. |
| beta.1: tester API and fixed clock | desktop tests and icon snapshots | Migrate coordinates and key methods; serialize signal graph access; check reactive diagnostics and mounted element identity. |
| beta.1: Linux GTK4/Vulkan; beta.4 NVIDIA startup fix | Linux packaging/native runtime | Native Linux verification is separate from Windows; do not infer Linux runtime success from a Windows build. |

Additional silent changes checked against the guide: explicit style color
constructors; palette colors must be resolved before mixing; painter border
width/radius argument order; animation defaults and enter/exit attributes;
focus is a one-time action; reactive window/theme values; image formats;
Markdown path links; element size readers; and context capture before starting
goroutines.

Beta.2 only adjusts prerelease distribution and CLI initialization. Beta.4
restores Markdown code backgrounds and table sizing, corrects duplicate heading
anchors and collection transitions, and adds `BreakAll` and menu styles.
Beta.5 fixes element-reader leaks, virtual-list wheel scrolling, horizontal
measurement and the Windows DWM top line; it also improves migration and vet
diagnostics. Beta.6 fixes subscriptions running after element removal, editor
binding disposal, theme fades under disabled animations, input labels and
terminal Command+C handling. Its migration tool also avoids rewriting already
migrated APIs. These lifecycle fixes directly affect Carrel's frequently
switched chats, diffs and panels, so beta.6 is preferred to beta.5.

## Performance and acceptance

Retained elements, native hover styles and signal-bound text can avoid rebuilding
the window on terminal repaint or streamed output. Keyed collections must keep
virtualization; inactive panels must release subscriptions. No per-frame full
application rebuild or background busy loop should be introduced. Potential
upstream improvements are not treated as measured Carrel performance gains.

Acceptance includes build, MyGo vet, the full Go suite, reactive diagnostics,
and Windows native checks of theme and panel changes, terminal shortcuts and
PTY input, streaming Markdown, diff editing and clean process exit. Native
smoke checks use an isolated data directory. Record actual results below as
checks complete.

## Implementation

The desktop and icon tools use beta.6's retained native elements, style
attributes, signal-bound inputs, keyed virtual lists and event callbacks.
`reactive_model.go` publishes domain-model changes on the UI thread, using
memos to stop unchanged values before they reach mounted controls. Worker
results use a coalesced `Context.Post` drain, including while minimized.
Process discovery creates Chat readers for already-mounted visible terminals,
and native focus/blur events also publish state. Appearance has its own subscription so ordinary input does not recompute
theme styles. This bridge preserves the existing persistence and background
models; it does not rebuild the window on each publication.

Chat, remote conversations, files, tasks, Git panels and settings now subscribe
to the values they display. Small regions with changing structure use explicit
snapshots. Inputs and scroll hosts stay outside those regions where their
identity matters. Virtual lists retain keys, scroll anchoring and follow-end;
editor/diff options call `Refresh()`. Theme changes preserve composer focus,
selection and drafts. Component timers and subscriptions have cleanup hooks.

Terminal `Options.OnKey` routes application shortcuts before terminal handling
and preserves input activity tracking and unhandled shell keys. A regression
test uses the production terminal constructor to check settings shortcuts and
Ctrl+C. No real agent CLI is launched by the migration checks.

The automatic migration notes have been audited and removed. UI tests use
the new tester API, publish direct fixture edits through the window context,
and exercise real event publication for worker/input updates. Dedicated
regressions assert `Untracked()`, `StaticEffects()` and `OwnedWrites()` are
empty and verify window cleanup, changed-input callbacks, chat theme changes
and remote metadata updates without losing input state.

## Validation (Windows amd64, Go 1.27.3)

Build and static checks passed:

```
go build . ./cmd/... ./internal/... ./tools/...
go vet . ./cmd/... ./internal/... ./tools/...
go tool mygo vet ./internal/desktop
go tool mygo vet ./tools/icon
```

MyGo beta.6's vet command accepts one app directory, not a list of package
patterns. The existing ignored `artifacts/` directory contains old Go source
and checkouts, so package commands explicitly cover all repository source
roots instead of including those unrelated artifacts with a root `./...`.
The final full suite completed on 2026-12-08 with exit code 0:

```
MYGO_GHOSTTY_VT=<matching beta.6 ghostty-vt.dll>
go test -p 1 -vet=off . ./cmd/... ./internal/... ./tools/... -v -timeout=15m
```

All 21 packages with enabled tests passed: 612 top-level tests passed and 43
were skipped by their environment or opt-in guards. Another 12 packages have
no tests. The desktop package completed in 307.364 seconds. Skipped checks
include live herdr-core and installed-agent integration, browser fixtures,
optional screenshots, live service/accounting checks and platform-specific
fixtures. These skips are not evidence that those integrations passed.

After recovering the completed run, Go vet and MyGo vet were rerun successfully
against the final source, and formatting was normalized. No behavior changes
were made after the passing full suite.

The packaged native build passed with `GOFLAGS=-tags=mygo_nowebview` and
`go tool mygo build -skip-installer`. The native self-test used isolated data,
the matching Ghostty DLL and `CARREL_SMOKE_CHAT=1`, `CARREL_SMOKE_TASKS=1`.
It verified a visible native window with no WebView, PTY round-trip, background
updates while minimized, light/dark transitions retaining the same terminal,
chat anchors and terminal switching, diff rendering, activity and task
tracking. Captures were inspected; stderr was empty and the process exited,
closing its window. Real agent smoke options were disabled.

Local evidence is under `artifacts/mygo-upgrade/`: `native-smoke-verified/smoke.json`,
the `native-theme-*`, `native-chat-diff` and `native-tasks` captures,
`build-final.log`, `go-vet-final.log`, `vet-final.log`, `vet-icon-final.log`,
`remote-retained-final.log`, `native-regression-verified.log`,
`git-regression-verified.log`, `full-acceptance.log`, `go-vet-resumed.log`
and `mygo-vet-resumed.log`.

The final native smoke exited with code 0 and reported a 62.8 MiB Go heap,
87.1 MiB Go system allocation and 26 goroutines, with PTY readiness in 2.87 seconds including the local PowerShell
profile. Process samples during the complete 16.3-second self-test peaked at
241.2 MiB working set and 253.1 MiB private memory. These are one-run observations
during active terminal/theme/chat/task checks, not idle measurements, total GPU
memory or an upgrade speedup claim. The retained frame benchmarks measured approximately
88 microseconds / 2,839 bytes per frame for the busy workspace fixture and
56 microseconds / 908 bytes with 100 worktrees. They measure repeated frames,
not model publication or live agent throughput, and were run alongside other
validation work; no before/after performance conclusion is drawn.

Linux/macOS native runtime behavior and real external-agent integration were
not exercised in this Windows validation. The dependency remains a prerelease.
