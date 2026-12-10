# Tasks

## Phase 1: Sidebar, Navigation, Agent Operations & Chat Parity

- [x] 1.1 Protocol & Host fixes: add optional `Prompt` (`json:"prompt,omitempty"`) to `remote.Operation`; fix `session_operations.go` (`operationProject`) to resolve `workspace.GeneralProjectID` via `sessionProject` and pass `op.Prompt` into `commandWithPrompt`; add unit tests in `internal/remote` and `internal/desktop`.
- [x] 1.2 Remote sidebar parity: update `devices.go` and `devices_view.go` to preserve `Updated`-descending session order, merge main checkout into project rows (nested worktrees only when extra worktrees exist), add `New conversation` button, client-side search filter, `Running` section, `Projects` section with `+` quick-create and branch/activity indicators, `Chats` (`General`) section, Agent icons, and immediate `syncDeviceConversation()` on session click.
- [x] 1.3 Remote main stage & Agent operations parity: add unified remote `New conversation` view (project/worktree picker, Agent pills, optional initial prompt, auto-open on `succeeded`), surface explicit operation disabled/readiness reasons, remove empty dropdowns when nothing is selected, and polish session header + segmented `Chat / Terminal` switch.
- [x] 1.4 Verify Phase 1: run `go vet -tags=mygo_nowebview`, `go tool mygo vet ./internal/desktop`, `internal/i18n` translation coverage test, and targeted `go test -tags=mygo_nowebview -count=1 ./internal/remote ./internal/desktop -run 'TestDevice|TestPhone|TestSessionOperation'`.

## Phase 2: Remote File & Git Inspector (`files/1` & `git/1`)

- [x] 2.1 Add `files/1` and `git/1` capability constants, request/response types, host interfaces, and server/client handlers in `internal/remote` with strict root-jailed path checks and payload bounds.
- [x] 2.2 Implement `files/1` and `git/1` in `phoneHost` (`internal/desktop/phone_files.go`, `phone_git.go`) running all filesystem and Git reads on background goroutines.
- [x] 2.3 Build remote right-hand `deviceInspector` (`Files`, `Changes`/Diff, `Graph`/Commit) in `internal/desktop/device_inspector.go` and `device_inspector_view.go` with graceful fallback for older hosts and zero local path/opener leakage.
- [x] 2.4 Verify Phase 2: add unit and `ui.NewTester` tests for `files/1`, `git/1`, path-traversal rejection, cancellation, and remote Inspector rendering; run `go vet`, `mygo vet`, and targeted test suites.
