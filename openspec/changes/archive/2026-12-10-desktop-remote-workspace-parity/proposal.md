# Proposal

## Why

When switching the Carrel desktop app to a paired remote device, the current experience degrades into a raw, alphabetically sorted directory tree with duplicate project/checkout layers, hidden navigation controls, silent disabled operation controls, a broken `General` project creation path, and no file/Git inspector. Users cannot reliably manage remote Agents or inspect remote repository state the way they do on the local workbench.

## What Changes

### Phase 1: Remote Sidebar, Navigation & Agent Operations Parity
- Align the remote sidebar with the local workbench:
  - Restore the top `New conversation` entry and client-side search filter for remote projects/sessions.
  - Add a `Running` section for active remote sessions, a `Projects` section with expand/collapse and per-project `+` quick-create actions, and a separate `Chats` section for `General` (projectless) remote sessions.
  - Merge a project's main checkout directly into the project row; render nested worktree rows only when additional worktrees exist, avoiding the duplicate same-name folder layer.
  - Sort remote sessions by `Updated` descending (with running/selected sessions never hidden behind "Show more") instead of alphabetical sorting, and display Agent icons, branch badges, and live running indicators.
  - Trigger immediate conversation/terminal synchronization upon clicking a remote session instead of waiting for the next polling cycle.
- Align remote Agent creation, lifecycle controls, and chat/terminal presentation:
  - Add a unified remote `New conversation` stage allowing users to pick a remote project/worktree (or `No project`), choose a launchable Agent (or `Terminal`), optionally enter an initial prompt, and auto-open the created session upon `succeeded` receipt.
  - Extend `remote.Operation` with an optional backwards-compatible `Prompt` field (`json:"prompt,omitempty"`) and fix `operationProject` in `session_operations.go` so creating or resuming sessions in the virtual `General` project succeeds instead of returning `project_gone`.
  - Surface explicit reasons when remote actions are unavailable (watch-only role, offline, missing `operations/1`, pending operation, or unready watermark) and never render empty dropdowns when no target is selected.
  - Align the remote session header, segmented `Chat / Terminal` mode switch, and message/composer layout with local Carrel while keeping strict local/remote isolation.

### Phase 2: Remote File & Git Inspector (`files/1` & `git/1`)
- Add read-only `files/1` and `git/1` capabilities to `internal/remote` with strict root-jailed path validation, bounded payload sizes, binary detection, and request cancellation.
- Implement `files/1` and `git/1` handlers in `phoneHost` (`internal/desktop`) running filesystem and Git operations exclusively on background goroutines.
- Add a remote right-hand `deviceInspector` panel (Files tree + read-only file preview, Git Changes + Diff, Git Graph + Commit details) sharing Carrel's visual language while enforcing zero local filesystem/opener/Git fallback and graceful degradation on older hosts without `files/1` or `git/1`.

## Capabilities

### New Capabilities
- `remote-workspace-inspector`: Read-only remote file tree, file preview, Git status/diff, and Git commit graph via `files/1` and `git/1` capabilities rendered in the desktop remote Inspector panel.

### Modified Capabilities
- `device-session-navigation`: Align remote desktop sidebar hierarchy, ordering, search, unified `New conversation` launch (with optional initial prompt and `General` project support), explicit operation readiness feedback, and immediate session sync while preserving all isolation and security invariants.

## Impact

- `internal/remote`: Optional `Prompt` on `Operation` (Phase 1); `files/1` and `git/1` protocol messages, capability constants, host interfaces, and client/server handlers (Phase 2).
- `internal/desktop`: Remote sidebar, center stage, `New conversation` view, session operation host fixes (`session_operations.go`), chat/terminal header polish (Phase 1); `phone_files.go`, `phone_git.go`, and `device_inspector.go` / `device_inspector_view.go` (Phase 2).
- `internal/i18n`: Bilingual strings for any new remote UI labels and readiness notices.
- Pure Go + MyGo Native UI only; zero WebView dependencies; backwards-compatible with existing paired hosts.
