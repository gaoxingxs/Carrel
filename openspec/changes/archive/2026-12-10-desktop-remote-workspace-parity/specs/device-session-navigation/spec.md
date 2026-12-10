# device-session-navigation Delta Specification

## ADDED Requirements

### Requirement: Local-Parity Remote Sidebar Structure and Ordering
The desktop remote sidebar SHALL present a paired device's projects, worktrees, running sessions, and general chats using the same mental model as the local Carrel workbench, without duplicating a project's main checkout as a nested same-name row.

#### Scenario: Main checkout merged into project row
- **WHEN** a remote host reports a `project` entry and its corresponding main `checkout` entry (`CheckoutKey(projectID, "")`)
- **THEN** the sidebar renders sessions belonging to the main checkout directly under the `project` row
- **AND** nested `checkout` rows are rendered only for additional non-main worktrees.

#### Scenario: Sessions ordered by recency with Running and General sections
- **WHEN** a remote directory contains multiple sessions across projects and `General`
- **THEN** sessions within each project/worktree and `Chats` section are ordered by `Updated` descending (most recent first) rather than alphabetically
- **AND** active (`running` or `starting`) sessions appear in a top `Running` section for one-click access
- **AND** `General` project sessions appear in a dedicated `Chats` section separate from user projects.

#### Scenario: Client-side remote search filter
- **WHEN** the user types a query in the remote sidebar search box
- **THEN** the sidebar filters visible remote projects, worktrees, and sessions in memory without issuing extra network requests or mutating `workspace.State`.

#### Scenario: Immediate session sync on selection
- **WHEN** the user clicks a remote session row in the sidebar or `Running` section
- **THEN** the desktop app immediately updates selection and triggers `syncDeviceConversation()` without waiting for the next polling timeout.

### Requirement: Unified Remote New Conversation and Operation Readiness
The desktop remote workspace SHALL provide a unified `New conversation` entry and stage for launching remote Agents (with an optional initial prompt) and SHALL clearly explain why remote operations are unavailable instead of silently disabling controls.

#### Scenario: Launch remote Agent with optional initial prompt
- **WHEN** an operator starts a new remote session with a target project/worktree (or `General`), a launchable Agent, and an optional initial prompt
- **THEN** the client submits an `operations/1` `create` operation carrying the optional `prompt` field
- **AND** the host resolves `General` via `sessionProject` without failing with `project_gone` and passes the prompt to `commandWithPrompt`
- **AND** upon receiving a `succeeded` receipt with a `sessionId`, the desktop client automatically selects and opens the newly created session as soon as it is present in the remote directory.

#### Scenario: Explicit disabled reason and no empty target controls
- **WHEN** the user is viewing a remote device that is offline, watch-only, missing `operations/1`, waiting for watermark sync, or has an active/unreviewed operation
- **THEN** the UI displays a clear, truthful reason why operations are currently unavailable
- **AND** when no project or checkout is selected, the UI never renders empty Worktree/Agent dropdowns.
