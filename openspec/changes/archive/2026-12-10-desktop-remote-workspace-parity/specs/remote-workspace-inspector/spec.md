# remote-workspace-inspector Specification

## Purpose
Provide read-only remote file browsing, file preview, Git status/diff, and Git commit graph inspection in the desktop Carrel workbench when viewing a paired remote device, matching the local Inspector experience while enforcing strict root-jailed host access and zero local path leakage.

## ADDED Requirements

### Requirement: Capability-Gated Read-Only Remote Files (`files/1`)
A remote host MAY advertise `files/1` to allow paired clients to list directories and read bounded file previews strictly inside an authorized project or worktree root.

#### Scenario: Root-jailed directory listing and bounded file read
- **WHEN** a client requests `files-list` or `files-read` for a valid `(project, checkout)` and relative path
- **THEN** the host executes filesystem reads on a background goroutine, rejects path traversal (`..`, absolute paths, or symlink escapes outside the checkout root), enforces byte limits, and marks binary or truncated files truthfully.

#### Scenario: Graceful degradation on older hosts
- **WHEN** a paired host does not advertise `files/1`
- **THEN** the desktop remote Inspector indicates that remote file inspection is unsupported by the host without attempting any local filesystem access.

### Requirement: Capability-Gated Read-Only Remote Git (`git/1`)
A remote host MAY advertise `git/1` to allow paired clients to inspect branch/status, file diffs, and commit graph history for an authorized remote checkout.

#### Scenario: Remote Git status, diff, and graph inspection
- **WHEN** a client requests `git-status`, `git-diff`, `git-graph`, or `git-commit` for a valid `(project, checkout)`
- **THEN** the host executes Git queries on a background goroutine against that checkout root and returns bounded, cancellable responses
- **AND** switching device, project, or checkout cancels pending Inspector requests and discards stale responses.
