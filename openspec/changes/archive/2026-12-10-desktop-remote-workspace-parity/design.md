# Design: Desktop Remote Workspace Parity

## 1. Architectural Principles & Invariants

1. **Strict Local/Remote Isolation**: Remote projects, checkouts, sessions, files, and Git records never mutate `workspace.State`. Switching back to "This computer" restores local state untouched. Remote paths never enter local file openers, local Git commands, or local terminal spawners.
2. **Backwards Compatibility**:
   - Phase 1 works against existing `directory/1` + `operations/1` + `chat-stream/1` + `terminal-stream/1` hosts without requiring protocol breaks. Adding `Prompt string \`json:"prompt,omitempty"\`` to `remote.Operation` preserves `Operation.Digest()` when `Prompt` is empty.
   - Phase 2 gates remote Inspector tabs on negotiated `files/1` and `git/1` capabilities; older hosts degrade gracefully with an explicit capability notice.
3. **Single Active Stream / Bounded Background Work**:
   - Only the selected remote device maintains an active connection; only the currently visible remote session streams chat/terminal; only the selected remote project/checkout queries `files/1` or `git/1`.
   - Switching device, project, checkout, or session cancels prior in-flight requests and rejects stale responses by generation/request ID.
   - All filesystem and Git work on the host runs on background goroutines; UI state is mutated only on the main UI thread.
4. **Native MyGo UI Parity**:
   - Reuse Carrel's existing native components (`navButton`, `iconButton`, `toneButton`, `agentIcon`, `card`, `composerFace`, `markdown.View`, `indexedList`, `segmented` controls) so remote views feel native to Carrel rather than a separate debug panel.

## 2. Phase 1 Design: Sidebar, Agent Operations & Chat Parity

### 2.1 Sidebar Hierarchy & Ordering (`devices.go`, `devices_view.go`)
- **Directory Preservation & Sorting**:
  - Stop globally sorting `v.entries` alphabetically by `Name`. Instead, preserve structured grouping and sort sessions by `Updated` descending (tie-break by `Name`, `ID`), and projects by most recent activity / name.
- **Main Checkout Merging**:
  - `phone_directory.go` emits a `project` entry (`ID: p.ID`) and a main `checkout` entry (`ID: workspace.CheckoutKey(p.ID, "")`, `Project: p.ID`, `Name: p.Name`, `Path: p.Root`).
  - When rendering the sidebar tree, identify a project's main checkout (`c.Project == p.ID && (c.ID == workspace.CheckoutKey(p.ID, "") || (c.Path != "" && c.Path == p.Path && c.Name == p.Name))`).
  - Attach main-checkout sessions directly under the `project` row at depth 1; only render a separate `checkout` row for non-main worktrees (e.g., `feature/...` or a checkout whose `ID`/`Name` differs from the main checkout, such as test fixtures where a project has only a `feature/remote` worktree).
  - Preserve project's launchable agents and branch badge from its main checkout (or first available checkout) so clicking `+` on a project row opens Remote New Chat pre-targeted to that project/checkout.
- **Sections**:
  1. Top nav (`sidebar-nav`): `devicePicker()`, `New conversation` button (`remote-new-chat-button`), and client-side `Search` filter (`remote-filter`) filtering remote projects/checkouts/sessions in memory without extra RPCs.
  2. `Running` section: lists all remote sessions with `State == "running" || State == "starting"`, showing Agent icon, session name, project badge, and green running dot. Clicking selects and immediately syncs the session.
  3. `Projects` section: header with project count and expand/collapse all; each non-General project row shows folder/chevron, project name, optional branch badge, activity dot, and `+` quick-create button. Sessions under each project/worktree show Agent icon, name, running dot, and subagent indentation, with a "Show more" fold (`sessionsShown = 5`) that never hides the selected or running session.
  4. `Chats` section (`workspace.GeneralProjectID`): rendered below `Projects` when General remote sessions exist (or when the host supports creating General sessions), with `+` quick-create pre-targeted to `No project`.
- **Immediate Sync on Click**:
  - Clicking any remote session sets `v.project, v.checkout, v.session`, clears `v.newChatOpen`, and calls `a.syncDeviceConversation()` immediately instead of waiting for the 500 ms `client.Next` timeout.

### 2.2 Host Fixes (`internal/remote/operations.go`, `internal/desktop/session_operations.go`, `internal/desktop/phone_directory.go`)
- **`General` Project Resolution**:
  - In `session_operations.go`, change `operationProject` to use `a.sessionProject(id)` (which handles `workspace.IsGeneralProject(id)` by returning `a.generalProject()`) instead of `a.state.Project(id)` for both `create` and `resume`/`restart`.
  - In `phone_directory.go`, ensure `General` project is emitted when the host supports launching agents (or always when `hasGeneral` is true; also allow `operationProject` to resolve `workspace.GeneralProjectID` even when no prior General session exists yet).
- **Initial Prompt Support**:
  - Add `Prompt string \`json:"prompt,omitempty"\`` to `remote.Operation`.
  - In `sessionOperationPlan`, carry `prompt string`; in `prepare()`, pass `p.prompt` to `commandWithPrompt(...)` and derive a cleaner initial session name when `prompt` is non-empty (matching local `spawnAgentChild`).

### 2.3 Main Stage & Agent Operations (`devices_view.go`, `device_operations_view.go`, `device_operations.go`, `device_chat_view.go`)
- **Unified Remote New Conversation View**:
  - Shown when `v.newChatOpen` is true or when no session/project/checkout is selected (`entry().ID == ""`).
  - Matches local `newChatView()` styling: centered container, device subtitle, raised composer card with multi-line prompt `TextArea`, target Project/Worktree selector (including `No project` / General when supported), Agent pill selector populated from the target checkout's `Launch` list, and primary `Start session` / `Send` button.
  - Submitting calls `submitDeviceOperation(v, remote.Operation{Action: "create", Project: ..., Checkout: ..., Agent: ..., Prompt: ...})`.
  - When a `create` operation transitions to `succeeded` with a non-empty `Result.SessionID`, record `v.pendingOpenSession = r.SessionID` so as soon as that session appears in `v.entries` (immediately or on the next directory delta), the client automatically selects it, closes `newChatOpen`, and calls `syncDeviceConversation()`.
- **Explicit Operation Readiness / Disabled Reasons**:
  - Add `deviceOperateBlockReason(v *deviceView) string` explaining why operations are disabled (offline, watch-only, missing `operations/1`, waiting for watermark sync, operation in progress, or prior operation error). Display this clearly as a subtle status hint rather than silently disabling buttons.
  - Never render `remote-create` controls with empty dropdowns when `e.ID == ""`.
- **Session Header & Segmented `Chat / Terminal` Switch**:
  - Compact top bar for a selected session: Agent icon + session name + state pill + segmented `Chat | Terminal` toggle + Stop/Resume/Restart/Close actions.
  - Preserve all existing accessibility labels/keys expected by tests (`T("New session")`, `T("Stop process")`, `T("Restart")`, `T("Resume")`, `T("Reviewed result")`, `T("Watch only")`, `T("Last known state")`, `T("This computer")`, `T("Edit device")`, `T("Devices")`).

## 3. Phase 2 Design: Remote Inspector (`files/1` & `git/1`)

### 3.1 Protocol Capabilities (`internal/remote/`)
- `CapabilityFiles = "files/1"`:
  - `files-list`: `{t:"files-list", reqId, project, checkout, path}` -> `{t:"files-list", reqId, entries:[{name, path, dir, size, modTime}], error}`
  - `files-read`: `{t:"files-read", reqId, project, checkout, path, maxBytes}` -> `{t:"files-read", reqId, content, binary, truncated, size, error}`
- `CapabilityGit = "git/1"`:
  - `git-status`: `{t:"git-status", reqId, project, checkout}` -> `{t:"git-status", reqId, branch, ahead, behind, staged, unstaged, untracked, error}`
  - `git-diff`: `{t:"git-diff", reqId, project, checkout, path, staged}` -> `{t:"git-diff", reqId, diff, truncated, error}`
  - `git-graph`: `{t:"git-graph", reqId, project, checkout, limit}` -> `{t:"git-graph", reqId, commits, error}`
  - `git-commit`: `{t:"git-commit", reqId, project, checkout, hash}` -> `{t:"git-commit", reqId, commit, files, diff, error}`
- **Security**:
  - Host resolves `(project, checkout)` via `operationProject` / checkout lookup; relative `path` is cleaned and verified to stay strictly within the checkout root (rejecting `..`, absolute paths, and symlink escapes).
  - Read-only in Phase 2 (allowed for both operator and `watch` roles).

### 3.2 Desktop Remote Inspector (`internal/desktop/device_inspector.go`, `device_inspector_view.go`)
- In `workspaceContent()`, render `deviceCenter(v)` alongside a resizable/toggleable right-hand `deviceInspector(v)` when a remote project/checkout/session is active.
- Tabs: `Files` | `Changes` | `Graph`.
- Local file panel shortcut (`Show or hide the file panel`) stays isolated from local workspace state; remote Inspector uses remote-scoped state on `deviceView`.
