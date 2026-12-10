# MyGo beta.10 upgrade

## Assessment before changing the dependency (2026-12-09 – 2026-12-10)

The committed baseline version is `github.com/egoist/mygo v1.0.0-beta.8`; the target is `v1.0.0-beta.10`. One intermediate release exists (`v1.0.0-beta.9`). Both release notes and the full commit comparisons (`beta.8...beta.9`: 14 commits; `beta.9...beta.10`: 25 commits) were reviewed against Carrel's codebase.

Sources:

- [beta.9 release notes](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.9)
- [beta.8 to beta.9 source comparison](https://github.com/egoist/mygo/compare/v1.0.0-beta.8...v1.0.0-beta.9)
- [beta.10 release notes](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.10)
- [beta.9 to beta.10 source comparison](https://github.com/egoist/mygo/compare/v1.0.0-beta.9...v1.0.0-beta.10)

## Breaking changes check

Neither `v1.0.0-beta.9` nor `v1.0.0-beta.10` declares Breaking Changes. Codebase-level verification across `internal/` and `tools/` additionally checked undocumented compatibility risks:

- **Internal interfaces (`beta.9`)**: New methods on MyGo's internal `NavigationBackend` interface apply only to mobile backends; Carrel neither implements that interface nor imports MyGo internal packages.
- **`OnPointerMove` coordinate space (`beta.10`, #3192)**: `OnPointerMove` now unposes coordinates into element-local space under `style.X`/`Y`/`Scale` and `Draggable`. Carrel has zero `OnPointerMove` or `Draggable` call sites, so no existing pointer math is broken.
- **`Theme.Radius` restoration (`beta.10`, #3185, #3189)**: Built-in controls again inherit `Theme.Radius` while explicit `s.Radius(...)` calls remain intact. Carrel sets `t.Radius = radiusControl` in `internal/desktop/style.go:162`, matching its design tokens without conflicting with explicit pill/surface radii.
- **Editor / DiffView / Markdown APIs (`beta.10`)**: `editor.DiffView`, `editor.DiffState.Refresh`, `editor.DefaultTheme`, `ui/markdown`, and `ui/markdown/parser.Parse` signatures are unchanged.
- **Terminal plugin and module requirements**: Unchanged across `beta.8 → beta.10`; `go mod tidy` changed no other module versions.

## Compatibility and opportunities

### v1.0.0-beta.9 changes (14 commits)

| beta.9 change | Carrel impact and adaptation | Verification |
| --- | --- | --- |
| Wheel notch continues from interpolated glide position (#3179). | Benefits scroll containers and virtual lists in project navigation, chat, Git history, and running-agent lists. No workaround or API adaptation needed. | Graph wheel, chat scroll/anchor, picker, and sidebar tests; native window smoke. |
| Retain glyphs used in the preceding 360 frames when atlas space permits (#2982). | Can reduce rerasterization when returning to chats, documents, or earlier scroll positions; atlas eviction can retain more memory (4 MiB per-atlas budget, not a hard total cap). Measure rather than assume improvement. | Same-machine frame/typing benchmarks and native smoke resource samples. |
| Large text shadows use three box blurs at sigma >= 3 (#2984). | No direct `TextShadow` calls in Carrel; no styling changes required. | Rendering and light/dark theme tests. |
| `ShowInactive` preserves foreground when maximizing (#3175). | Used by native smoke helpers; normal window activation calls unchanged. | Windows native window, PTY, and exit smoke. |
| Vulkan uses first usable GPU instead of preferring integrated GPU (#3012). | Can prevent GTK/NVIDIA cross-GPU import crashes on hybrid Linux systems; may select discrete GPU. `MYGO_GPU_DEVICE` remains an explicit override; Carrel does not force one. | Linux amd64/arm64 cross-compilation checks API compatibility; power/launch requires real hybrid-GPU Linux hardware. |
| ReduceMotion changes request a repaint (#3171). | Benefits motion helpers, usage drawings, and animated panels without new subscriptions. | `TestReducedMotion` and daily dashboard tests. |
| `s.Blur` works without linking motion engine (#3183). | No direct static `s.Blur` calls in Carrel. | Native rendering and theme tests. |
| Sidebar shortcuts, disabled/hidden group members (#3182, #3174). | Carrel builds custom sidebar rows/buttons (no `ui.Sidebar`, `RadioGroup`, `ToggleGroup`, or `SplitButton`). | Existing shortcut, navigation, and sidebar tests. |
| `NewTesterWith` shares fresh locale/text/scale setup with `NewTester` (#3173). | Carrel uses `NewTester` via its shared fixture wrapper; behavior intact. | Native `ui.NewTester` test suite. |
| Native mobile sheets, Android glyph positioning (#3176, #2983). | Not adopted: Carrel's phone UI is a browser page served by `internal/remote/web`, not a MyGo mobile app. | Desktop builds and remote tests. |
| `migrate-ui` preserves multiline TODO syntax (#3172). | Carrel is already on retained UI; no migration rerun needed. | Build, Go vet, and MyGo vet. |

### v1.0.0-beta.10 changes (25 commits)

| beta.10 change | Carrel impact and adaptation | Verification |
| --- | --- | --- |
| Windows precision touchpad two-finger scroll via DirectManipulation (#2511, #3201, #3209). | Directly improves trackpad scrolling smoothness across chat, sidebar, file/diff views, and scroll containers on Windows laptops. No code changes required. | Windows native window verification; real touchpad verification requires touchpad hardware. |
| Windows launch no longer flashes white before first frame (#3232, #3234). | Directly fixes startup white flash in `Carrel.exe` (`internal/desktop/app.go:550`). | Windows native packaged build and window smoke. |
| Windows 10 `TitleBarHidden` removes white left/right/bottom active edge (#3197, #3206). | Directly applies because Carrel uses `TitleBarStyle: mygo.TitleBarHidden` (`internal/desktop/app.go:550`). No adaptation needed. | Windows native build; edge rendering requires Windows 10 visual check. |
| `Theme.Radius` rounds built-in controls again while preserving explicit `s.Radius` (#3185, #3189). | Applies directly: `makeTheme` sets `t.Radius = radiusControl` (`internal/desktop/style.go:162`). No conflicting workarounds to remove. | `ui.NewTester` theme, menu, and controls tests. |
| `TextArea` scrollbars accept presses/drags without focusing or selecting (#3196, #3199); pressing scrollbar stops wheel glide (#3193). | Directly improves multi-line `ui.TextArea` inputs across chat composer (`chat_composer.go`), commit/merge messages (`git_write.go`, `task_merge.go`), dialogs (`dialogs.go`), and remote/question inputs. No adaptation needed. | `TestChatComposer`, `TestChatControls`, and dialog tests. |
| Binding reading editor (`State.Version()`, `CursorPos()`, `Selections()`) after app edit no longer flagged as signal write (#3188). | Prevents false reactive diagnostics on editor-backed views (`editor.go`, `chat_detail.go`). | `go tool mygo vet ./internal/desktop` and editor/diff `ui.NewTester` tests. |
| `editor.DiffView` follows `LightDark`/`Palette` themes & dark fold bars (#3208, #3214); `DiffState.Refresh` reflects replaced `Old`/`New` (#3219). | Directly benefits `documentView` (`editor.go:436-437`) and `chat_diff.go:252-254`, which call `st.Refresh()` on `editor.DiffState`. No workaround removal required right now. | `TestDiff` and `TestChatDiff`. |
| `Combobox`/`Select`/`Autocomplete`/`TokenField` filter once per change instead of 3x (#3213). | Directly benefits `ui.SelectBase` and `ui.ComboboxBase` in `design.go`, `devices_view.go`, `general_chat.go`, and `onboarding.go`. | `TestPicker` and onboarding/general-chat tests. |
| `ui/markdown` `ExtDollarMath` reads digit-led math like `$1+z$` while keeping `$5 and $10` as text (#3225, #3228). | Carrel uses `ui/markdown` and `parser.Parse(text)` (`chat_detail.go:81`, `chat_ui.go`, `editor.go`). Improves math rendering accuracy with no breaking change. | Chat and markdown rendering tests. |
| Linux `Ctrl+V` key ordering (#3221, #3222) and menu role shortcuts (#3202). | Improves Linux desktop paste/shortcut reliability; no Carrel code change required. | Linux cross-compilation; runtime requires Linux desktop. |
| D3D11 caches unchanged image/canvas blur (#3215); editor reuses CRLF/CR save buffer (#3103). | Passive runtime improvements when blur or CRLF/CR editor save paths run; no direct `s.Blur` calls in Carrel. | Build and rendering tests. |
| Windows `mygo/watch` reuses unchanged directory entries (#3210). | **No automatic impact on Carrel**: Carrel watches files with `github.com/fsnotify/fsnotify` (`internal/desktop/watch.go`, `internal/agents/catalog.go`), not `mygo/watch`. Potential future simplification/optimization if Carrel migrates off `fsnotify`, out of scope for this upgrade. | N/A. |
| `Draggable` copy theme/jitter (#3204, #3205, #3207), `OnPointerMove` coords (#3192), `richtext` `OnPointer` (#3218), Android back/Router (#3186, #3187, #3194), rotated/scaled CPU glyph (#3191). | Not used directly by Carrel (`OnPointerMove`, `Draggable`, `richtext`, and mobile Router are absent from `internal/`). | Full build and vet. |

## Local correctness fix included

MyGo's reactive check (`mygo vet`) exposed an existing application-side signal write in the empty menu popup constructor (`internal/desktop/menu.go`). Empty-menu dismissal now runs through `ui.Current().Post` with an `ui.OnCleanup` guard so a dismissed popup cannot close a later one. `internal/desktop/menu_test.go` (`TestEmptyAppMenuClosesAndReopens`) covers repeated empty popover and context-menu opens, reopening with available actions, action execution, and reactive invariants. This is a local correctness fix, not a MyGo API incompatibility.

## Validation results (2026-12-10, v1.0.0-beta.10)

- **Dependency pin**: `go.mod` and `go.sum` are pinned to `github.com/egoist/mygo v1.0.0-beta.10`; `go mod tidy` changed no other module versions.
- **Static analysis**: Passed `go vet` (default and `-tags=mygo_nowebview`) across `. ./cmd/... ./internal/... ./tools/...`, `go tool mygo vet ./internal/desktop`, and `go tool mygo vet ./tools/icon`.
- **Builds & cross-compilation**: Passed Windows native packaged build (`go tool mygo build -skip-installer` with `-tags=mygo_nowebview` -> `dist/windows-amd64/Carrel.exe`, 33.6 MB) and `CGO_ENABLED=0` `-tags=mygo_nowebview` compilation for `windows/amd64`, `linux/amd64`, `linux/arm64`, `darwin/amd64`, and `darwin/arm64`.
- **Tests (`ui.NewTester` & backend)**:
  - Passed targeted native UI suite on `beta.10` (`-tags=mygo_nowebview -count=1`): `TestEmptyAppMenu|TestDiff|TestChatComposer|TestChatDiff|TestChatControls|TestTheme|TestReducedMotion|TestPicker|TestSidebar` (9.86s), including `TestEmptyAppMenuClosesAndReopens/popover` and `/context` (0.37s).
  - Passed backend packages: `internal/agentadapters/antigravity`, `internal/agentexec`, `internal/agentproc`, `internal/agentregistry`, `internal/agents`, `internal/appupdate`, `internal/conversationsearch`, `internal/datadir`.
  - Full-suite single-run hit the 600s job limit on Windows and is **not** marked as full-suite passed.
- **Windows native smoke (`artifacts/mygo-beta10-upgrade/native-smoke/smoke.json`)**:
  - Passed: `nativeWindow: true`, `visible: true`, `webview: false`, `ptyRoundTrip: true` (`ptyReadyMilliseconds: 5500`), `updatesWhileMinimized: true`, `EXIT_CODE=0` (window and shell exited cleanly; `goHeapBytes: 13.87 MB`, `goroutines: 24`).
  - **Environment caveat observed**: In both `beta.10` smoke runs launched from the non-foreground background session, after `a.win.Minimize()` followed by `a.win.Restore()`, `minimized` remained `true` (0×0 client rect), causing `CapturePage()` to fail with `"mygo: the window's content has no size"` and leaving `themeSwitchRetainsTerminal: false` and `chatAnchorsAndTerminal: false`. Source inspection of `beta.9...beta.10` (`internal/windows/window.go`) confirmed that `Minimize()`, `Restore()`, and `IsMinimized()` were **not** modified in `beta.10` (only `frameBorder()` #3206 and `Show()`/`ShowInactive()` first-frame uncloak #3234 changed), and the same `captureError` / `themeSwitchRetainsTerminal: false` already occurred in `beta.9`'s smoke artifact. This is a Windows non-foreground restore/smoke environment issue rather than a `beta.10` regression; re-run `scripts/verify.ps1` in an active interactive desktop session for a full visual smoke pass.
