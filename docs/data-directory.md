# Data directory

Settings has one **Data directory** entry. New worktrees are always created in `<data>/worktrees/<repository-key>/<id>`. Windows defaults to `%APPDATA%/Carrel`; `--data` supplies an independent launcher location. A small `data-location.json` remains at that original location so later launches can find the chosen directory. Do not remove it with old backups.

Choosing another folder opens a dialog with three choices. The first is selected each time:

| Choice | Result on next start |
| --- | --- |
| Migrate settings and history; keep worktrees in place | Copy projects, sessions, terminal history, editor recovery copies, window layout, agent catalog and phone identity. Existing worktrees keep their paths. New ones use the new data directory. |
| Also migrate Carrel worktrees | Also copy managed, available worktrees, preserving staged/unstaged, untracked and ignored files. Repair Git registration and remap saved session paths. External and missing worktrees stay in place. |
| Use an independent data space | Open the selected folder's existing workspace, or a fresh workspace if empty. Do not copy the current workspace. |

Migration requires an empty destination outside the current data directory and project folders. The pending choice can be cancelled from Settings before restarting. Nothing moves while the app's data writer, editors or terminal connections are active.

The original app data is retained as a backup. When moving worktrees, original working files remain too; their `.git` pointer is renamed to `.git.carrel-backup-<change-id>` after successful Git repair, so the old copy cannot share a live index with the new checkout. Git objects remain in the original repository. Moving a worktree is not cloning or moving its main repository.

Carrel blocks worktree relocation while its terminals or dirty editors use those paths, and rechecks the core before relocation. Stop external programs using those worktrees as well. Locked worktrees and worktrees with submodules require keeping their current locations. Pending relocation blocks new terminals and worktree creation/removal until restart or cancellation. The default choice can keep terminal processes running: a stable core namespace follows the migrated workspace.

Copies run before the native window opens, using one reusable 128 KiB file buffer. A large dependency directory can make the next start take longer. Copies are staged on the destination volume, supporting cross-volume changes without loading files into memory. Source metadata and file size/time changes are checked; app-data symlinks are rejected and checkout symlinks are copied without following them. A receipt and launcher phase record allow resuming after publication. Git repair failure restores original registrations. If that recovery fails, startup stops instead of opening inconsistent paths. Incomplete copies are retained for recovery; they are not recursively deleted.

Existing worktrees in the legacy sibling `.carrel-worktrees` directory retain removal support. New worktrees save their canonical parent at creation; removal never derives ownership from the latest data directory setting.

## Validation (2026-11-17)

- Product package tests passed. The later MyGo 0.9.2 upgrade also verified that editor recovery copies follow the migrated data directory; see `VERIFICATION.md` for the upgrade checks.
- Migration and native UI race tests passed, including C-to-D volume copying, staged/unstaged/untracked/ignored content, interrupted Git repair, rollback, default/cancel choices, and legacy checkout removal. The opt-in core preflight test checks the installed CLI's presentation JSON as well as API-shaped fixtures.
- Windows build and Windows/darwin-arm64 vet passed. macOS runtime has not been exercised.
- The built native app migrated a temporary workspace and its checkout from C to D, opened a visible window without WebView, and completed a PTY round trip in the new path. Git status retained the untracked fixture file, and test child processes exited. Report: `artifacts/data-native-20261117-104900/report-final/smoke.json`.
