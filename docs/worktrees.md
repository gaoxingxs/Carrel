# Worktrees

Carrel treats a worktree as a checkout within a project. Several terminals and conversations can use the same checkout. Choosing another checkout changes the files, Git view, terminal tabs and the directory of new terminals. Existing processes keep running in their original directories.

## Interaction research

Reviewed official documentation on 2026-11-17:

| Product | Relevant interaction | Carrel decision |
| --- | --- | --- |
| [Conductor](https://www.conductor.build/docs/first-workspace), [Git worktrees](https://www.conductor.build/docs/concepts/git-worktrees) | A workspace represents a task/branch; multiple agents may share it; explicit workspace lifecycle | One checkout per task, independent of conversation lifetime |
| [Cursor](https://cursor.com/docs/configuration/worktrees) | Worktrees accompany parallel agents; setup, review/apply and cleanup have separate steps | Create/select explicitly; creation does not start an agent or dependency installer |
| [Paseo](https://paseo.sh/docs/worktrees) | New versus existing branch; workspace lifecycle is independent of agents | Explicit checkout selection and a new/existing branch form; session selection follows its original checkout |

These are documentation-based observations, not a hands-on comparison of installed competitor apps. Carrel keeps its MyGo native UI.

## Use

Projects with linked checkouts show `project → main checkout / worktrees → each checkout's sessions`. Projects without linked checkouts retain the flat session list. Click a checkout name to switch directly; its arrow only expands/collapses sessions. A branch name identifies the checkout and a tooltip shows its path. Selecting the current checkout is a no-op, including no Git reload. The selected row is tinted; a folded active project's header carries its selection. A checkout whose folder is gone, removed in Carrel or deleted outside it, is not listed, and neither are its sessions; the Worktrees dialog also skips Git registrations whose folder is gone (prunable).

The project's branch icon, Worktrees context menu, or Ctrl+Shift+N (Command+N on macOS) opens creation/management. Choose New branch and a starting revision, or Existing branch. Git refuses a branch already checked out elsewhere. Switching away and back restores the last terminal, split and open file tab in that checkout for the current app lifetime. Hidden tabs and dirty buffers are retained. The selected checkout itself survives restart, as before.

### Local Codeg reference (2026-11-17)

Inspected `D:/dev/code/other/codeg` source, without changing it or launching Codeg:

- `src/components/conversations/sidebar-conversation-grouping.ts:392,1419`: only repos with worktree children become containers; root and worktrees are sibling subgroups, each holding its own conversations. No child worktrees means no redundant root subgroup.
- `src/components/conversations/sidebar-conversation-list.tsx:461`: in tabs-follow-folder mode, the name selects a scope and a separate chevron folds it. The selected child gets the highlight; a folded container represents its hidden selected scope. Codeg offers this mode as a preference; Carrel already scopes terminal tabs to checkouts.
- `src/stores/folder-tabs-store.ts:23,102` and its tests: per-scope selection and file references survive switching, including deliberately empty selections. Carrel adopts this behavior without a new preference.
- `src/lib/branch-switch.ts:7` and `src/hooks/use-switch-to-branch.ts`: a branch already checked out in a worktree navigates there. Codeg can additionally check out other branches in the root. Carrel's sidebar only navigates existing checkouts and never runs checkout as a side effect of selection.

Carrel uses branch names with paths in tooltips, instead of Codeg's `alias [directory]` labels, to keep its narrower native sidebar compact. Its reusable row buffers and cached checkout/session mapping keep grouping off filesystem/Git paths. With 1,000 conversations, `BenchmarkWorktreeSidebarRows` measured 0.028 ms at zero worktrees and 0.096 ms at 100 worktrees; both measured 0 bytes and 0 allocations after warmup. This measures row organization only, not painting.

The project must use the repository root as its main folder. New managed checkouts live in the Carrel data directory under `worktrees/<repository-key>/<id>`. Settings exposes one Data directory setting for all app data; there is no separate worktree location setting. Existing checkouts beside projects in `.carrel-worktrees` remain usable and removable. Each new checkout records its canonical allocation parent so changing the data directory does not change ownership checks. See [Data directory](data-directory.md) for migration choices. Source folders inside the repository are remapped; extra folders outside it stay shared. Files, Git operations and Open with use the selected checkout. Selecting a conversation restores its original checkout. The selected checkout survives a restart.

Git worktrees created by other tools appear after opening or refreshing the dialog. Carrel can select and remove these registered linked checkouts; their branches stay. A detached checkout uses its folder name in the sidebar. A missing checkout's record is kept, though not shown, so resuming one of its sessions fails explicitly instead of silently using the main checkout.

## Correctness

- Git remains authoritative for branch occupancy and checkout metadata. Creation pins a new branch's starting commit; existing branches record the HEAD actually checked out. No branch reset, force checkout, automatic merge or setup hook runs.
- Creation and removal run in the background with bounded timeouts and output. Async reads carry request IDs; a late file/Git response cannot replace the selected checkout's view.
- Removal requires confirmation and preserves conversation history. A branch is deleted with the checkout only if it is still the branch Carrel created for that managed worktree. Before confirming branch deletion, Carrel counts in the background the branch's commits that the main checkout's HEAD lacks (`rev-list --count HEAD..branch`). A merged branch gets the plain confirmation; an unmerged one, or one that could not be checked, gets a warning naming the count and a red "Delete anyway" button. The branch is then force-deleted (`branch -D`) either way, and Git's note naming its last commit is shown so it can be recovered. Upstream state is not consulted: a pushed but unmerged branch is still warned of. Removal checks repository identity, registered linked checkout, canonical path, ownership, locks and missing state.
- Detached HEAD does not by itself block removal. Its commits must be retained by a local branch, remote-tracking branch or tag; otherwise Carrel asks the person to create a branch or tag first. The background check stops after finding one unretained commit. Other detached worktree HEADs and reflogs do not count as retained history. Removing a detached checkout never deletes a branch.
- Running/lost terminals, core reconnect/start/close in progress, unfinished local shutdown, dirty editors and pending file writes block removal. The app blocks new terminal/file writes during a worktree mutation.
- Modified, staged, untracked and conflicted content blocks removal, and the message lists those files. Ignored content (build output such as `dist/`) is listed in a second confirmation and deleted with the checkout only if the confirmed list still matches exactly what is there at removal time; anything new asks again. Index `assume-unchanged` and `skip-worktree` flags also block removal. Git performs its own final non-forced removal check.
- Removal is not an OS-wide transaction: another application must not write to the checkout while it is being removed. Carrel cannot stop arbitrary external writers. A failed operation keeps Git's recoverable state and reports the error; it does not recursively delete leftovers.
- A crash between Git creation and workspace persistence can leave a checkout discovered as external. Its files remain; use Git to remove it after review. There is no automatic background cleanup or pruning.

## Resource model

There is no per-worktree resident process, dependency copy, automatic dependency install or recursive source watcher. Only the active checkout and expanded directories are watched. Per-checkout and shared Git metadata are both watched; recursive Git ref directory subscriptions are capped at 256. Refs beyond that cap require manual refresh.

Discovery runs once per project root and when the dialog is opened/refreshed. Rendering uses cached project remapping, branch labels and session membership. Membership caching is invalidated when discovery changes checkout records. Files and Git load on selection; rapid switches cancel old Git/watch setup.

Standard Git worktrees share Git objects, but checkout files, dependencies, agents and build processes can still consume disk and memory. This version does not implement CoW/reflinks, a virtual filesystem, sparse checkout or dependency sharing. Those need independent platform and build-tool validation; sharing mutable dependency folders is not a safe default.

## Validation

Windows amd64, Intel i7-1165G7, MyGo 0.8.3:

- `go test ./... -count=1`: passed with the native terminal library enabled.
- Targeted `go test -race ... -run TestWorktree`: passed for Git, workspace persistence and native UI/terminal paths.
- Opt-in herdr-core test: original checkout restored after app detach/reopen; tab close waited for confirmed terminal removal. Test terminals use Carrel's isolated core session and are removed afterward.
- `go vet ./...`: passed on Windows and cross-vetted for darwin/arm64. macOS runtime behavior has not been tested here.
- `go tool mygo build -skip-installer`: passed.
- Nested-sidebar update: native UI tests cover selection versus folding, branch/session search, missing checkouts, and restoring terminal/split/file selections without losing dirty buffers. Full tests, targeted desktop race tests with the opt-in core test, both vet targets, and the Windows build passed. A fresh native smoke confirmed linked-checkout PTY round trip and child-process exit; results are in `artifacts/worktree-nav-native-20261117-100437/report/smoke.json`.
- Native window smoke: visible native window, no WebView, PTY round trip in the selected linked checkout; test child processes ended with the window. Go runtime 35,989,752 bytes, live Go heap 15,163,376 bytes; shell ready in 1,422 ms including shell startup. These are one-run observations, not a peak-memory guarantee.
- Tests exercise Chinese/space paths, branch collisions, occupied branches, invalid names, cancellation, disabled checkout hooks, ignored/untracked/modified files, hidden index flags, locked/main checkout protection, linked-index snapshots, stale UI responses, external discovery, persistence, extra-folder mapping and shared nested ref notifications.

`BenchmarkWorkspaceFrame` builds and software-paints a 1440×900 window with 480 sessions and eight terminal views. It is a different measure from the redraw-only budget in ROADMAP. Preliminary sequential measurements were 9.99–11.44 ms before and 9.97–10.30 ms after; background machine load caused other runs to vary substantially. These measurements cannot establish a precise latency regression percentage.

Initial selector implementation, three-run medians (`-benchtime=1s -count=3`; predates the nested sidebar):

| Measure | No remembered worktrees | 100 remembered worktrees |
| --- | --- | --- |
| Full frame allocations | 13,765 | 13,768 |
| Full frame allocated bytes | 553,632 | 552,741 |
| Full frame time | 27.95 ms | 24.64 ms |

The overlapping timing ranges (22.44–52.15 ms and 21.39–38.95 ms) indicate substantial environmental noise, not a demonstrated speedup. The allocation counts show the worktree list no longer causes proportional per-frame work. Cached membership lookup with 1/20/100 worktrees measured 44–69 ns/op, 0 bytes and 0 allocations across all nine runs. No disk/Git operation runs in those lookup or rendering paths. Idle process/disk behavior follows the event-driven design; a long-duration idle power measurement is still needed before release.

Reproduce with `MYGO_GHOSTTY_VT` pointing to the built native library:

```powershell
go test ./internal/desktop -run '^$' -bench 'BenchmarkWorkspaceFrame|BenchmarkWorktreeMembership' -benchmem -benchtime=2s -count=3
go test -race ./internal/gitrepo ./internal/workspace ./internal/desktop -run 'TestWorktree' -count=1
$env:CARREL_TEST_HC = '1'
go test ./internal/desktop -run '^TestWorktreeCoreRestoreAndClose$' -count=1
```
