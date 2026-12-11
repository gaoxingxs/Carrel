<p align="right">
  <a href="README.md">简体中文</a> | <strong>English</strong>
</p>

# Carrel

A native desktop workbench for AI Agent CLIs built with **Go + MyGo v1.0 Native UI**. Windows, file trees, Git panels, dialogs, and terminals are rendered natively with zero WebView or embedded browser—paired with end-to-end encrypted multi-device collaboration and a modern responsive Web workbench.

![Native Workbench](docs/images/native-workspace.png)

## Installation & Quick Start

Download the package for your platform from [GitHub Releases](https://github.com/gaoxingxs/Carrel/releases/latest):
- **Windows (amd64)**: Per-user installer or portable ZIP. Extract all files and run `Carrel.exe` (keep the bundled terminal library and assets alongside the binary).
- **Linux (amd64 / arm64)**: tar.gz, DEB, or RPM. Requires **GTK 4.14+** (built on Ubuntu 24.04).
- **macOS (Intel / Apple Silicon, 13.0+)**: Drag `Carrel.app` from the DMG into Applications (currently ad-hoc signed, not yet Apple-notarized).

Go to **Settings → About** to check your version, manually check for updates in the background (respecting system/env proxies without idle polling), and open release notes or issue tracker. See [Release Process](docs/releases.md) and [CHANGELOG](CHANGELOG.md) for details.

### Getting Started

1. On first launch, add a project folder (with optional extra directories) and optionally install [herdr-core](https://github.com/herdrdev/herdr-core) in one click.
2. Click **New conversation** at the top of the sidebar or press `Ctrl+Shift+T` (`⌘T`) to open a terminal and run `claude`, `codex`, etc., or launch Claude Code, Codex, Antigravity CLI, CodeBuddy Code, Pi, OpenCode, a custom CLI, or a projectless **General chat**.
3. Use the right inspector to browse files, review diffs, and inspect the commit graph; toggle **This session** to focus strictly on changes made since the agent started. Open the Command Palette (`Ctrl+Shift+P` / `⌘K`) to jump across commands, sessions, tabs, and projects.

> Carrel uses your locally installed CLIs and existing credentials—it never installs agents or handles logins on your behalf. Extra directories are forwarded via `--add-dir` (Claude/Codex) and `--include-directories` (Gemini), and all processes receive `CARREL_PROJECT_ROOT` and `CARREL_EXTRA_DIRS`. CLIs launched manually inside any terminal tab are automatically detected and added to the session list.

## Key Features

- **Monochrome Native UI & Translucent Backdrop Blur**: Pure neutral monochrome palette by default (with additional named presets in Settings) and native OS backdrop vibrancy behind the left sidebar and top tab bar (**Settings → Appearance → Window backdrop**: defaults to soft Mica / Tabbed, switchable to Frosted Acrylic or Off, automatically respecting light/dark themes and Reduce Transparency).
- **Dual Chat / Terminal Views**: Seamless native Chat and Terminal switching for Claude Code, Codex, Pi, CodeBuddy Code, Antigravity CLI, and OpenCode. The CLI keeps running in its terminal while Chat reads its persisted transcript—complete with inline full-text search (`Ctrl+F` / `⌘F`), prompt navigation, collapsible tool calls, and interactive questionnaire answers.
- **Project Groups, General Chats & Running Board**: Collapsible drag-and-drop project groups in the sidebar, a dedicated Running Agents section with an overview board, and projectless general chats stored under `chats/`.
- **Git Worktrees & Full Change Management**: Create, switch, discover external worktrees, and safely remove clean worktrees; inspect grouped staged/unstaged/untracked/conflict changes, preview diffs, generate one-shot commit messages with an agent, and push branches safely from the commit graph toolbar.
- **Four-Quadrant Tasks Board**: Press `Ctrl+Shift+D` (`⌘D`) to organize tasks across quadrants, drag to reprioritize, and spin up an isolated worktree + agent run directly from any task.
- **Usage Analytics & Daily Dashboard**: Offline token, cache hit-rate, and cost analytics across all 6 default agents, plus a top-bar daily usage popover with per-day/model/session drill-downs.
- **Persistent Terminals & Subagent Trees (`herdr-core`)**: When `herdr-core` (`hc`) is in `PATH`, closing Carrel detaches sessions cleanly so terminals and output resume on reopen; supports launching subagents and rendering collapsible `hc run --bg` subagent trees. Falls back to native ConPTY/PTY when `herdr-core` is not installed.
- **Multi-Device Remote Access & Modern Web Workbench**:
  - Enable **Settings → Device access** to connect over LAN, manual tunnels, Cloudflare Tunnel, Microsoft Dev Tunnels, or the self-hosted lightweight zero-trust WSS relay (`carrel-relay`, prebuilt binaries included in Releases).
  - All remote traffic is protected with **Noise IK end-to-end encryption**. Switch directly to remote Carrel desktops from the sidebar device switcher with synchronized Chat/Terminal and a read-only Remote Inspector (Files / Changes / Graph).
  - Includes a modern responsive Web workbench (`web/`, Monochrome × Apple Liquid Glass, mobile single-pane & desktop 3-pane) that deploys to Cloudflare in one click as a permanent HTTPS multi-device hub (pure LAN `http://` automatically falls back to the zero-dependency embedded shell in `internal/remote/web`):

[![Deploy to Cloudflare](https://deploy.workers.cloudflare.com/button)](https://deploy.workers.cloudflare.com/?url=https://github.com/gaoxingxs/Carrel/tree/main/web)

Or deploy to Cloudflare Pages from the command line:

```powershell
# Windows PowerShell (requires Node.js 20+; prompts Cloudflare login on first run)
.\scripts\deploy-pages.ps1 -ProjectName carrel-web
```

```bash
# macOS / Linux
./scripts/deploy-pages.sh carrel-web
```

Paste the deployed `https://<project>.<subdomain>.workers.dev` (one-click deploy) or `https://<project>.pages.dev` (CLI deploy) URL into **Settings → Device access → Hosted web shell URL**—Carrel automatically allowlists its `/ws` origin and generates multi-device pairing links and QR codes.

## Keyboard Shortcuts

Windows / Linux uses `Ctrl+Shift` and macOS uses `⌘`, leaving single-`Ctrl` bindings (such as `Ctrl+R`) untouched inside terminals.

| Windows / Linux | macOS | Action |
| --- | --- | --- |
| `Ctrl+Shift+P` | `⌘K` | Command palette (commands, sessions, tabs, projects) |
| `Ctrl+Shift+T` | `⌘T` | New terminal |
| `Ctrl+Shift+N` | `⌘N` | Manage worktrees |
| `Ctrl+Shift+O` | `⌘O` | Add project |
| `Ctrl+Shift+W` | `⌘W` | Close active tab |
| `Ctrl+Shift+D` | `⌘D` | Tasks board |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | Same | Switch tabs |
| `Ctrl+Alt+1…9` | `⌘1…9` | Jump to tab N |
| `Ctrl+Shift+J` | `⌘J` | Next agent needing attention |
| `Ctrl+Shift+\` | `⌘\` | Split view |
| `Ctrl+Shift+B` | `⌘B` | Focus mode |
| `Ctrl+Shift+R` | `⌘R` | Refresh files & Git |
| `Ctrl+,` | `⌘,` | Settings |
| `Ctrl+Shift+C` / `Ctrl+Shift+V` | `⌘C` / `⌘V` | Terminal copy / paste |
| `Ctrl+Wheel` | `⌘+Pinch` | Zoom terminal font |

## Development & Building

Building the desktop app requires **Go 1.27.3+** and Git—no npm, Node, CGO, or WebView2 required (Node.js 20+ is only needed when developing or building `web/`).

```powershell
$env:GOFLAGS = '-tags=mygo_nowebview'
go tool mygo dev
go tool mygo build -skip-installer
```

`go tool mygo` fetches, verifies, and stages the native terminal library into the build output (plain `go build` does not). After editing `mygo.json` or app artwork, regenerate Windows icons and version resources via `go run ./tools/icon -syso`.

```powershell
# Launch with a specific project and isolated data directory
.\dist\windows-amd64\Carrel.exe --project D:\code\my-project --data D:\carrel-data

# Tests and static analysis
go test -tags=mygo_nowebview ./cmd/... ./internal/... ./tools/...
go vet -tags=mygo_nowebview ./cmd/... ./internal/... ./tools/...

# Modern Web workbench dev & production build
cd web && npm install && npm run dev
```

## Data, Recovery & Footprint

- Default data lives in `%APPDATA%/Carrel` (`os.UserConfigDir()` on other platforms), storing `workspace.json`, `history/*.vt`, `chats/`, and `worktrees/`, and can be migrated safely from **Settings → General → Data directory**.
- Unsaved edits on OS shutdown/sign-out are written to `recovery/<timestamp>/` and surfaced on next launch for review.
- File trees load lazily with 450 ms event coalescing; Git queries are capped at 12 s / 4 MB; each terminal retains ~2 MB scrollback with up to 16 concurrent sessions.
- Local benchmark (Windows / AMD Ryzen 5 5600H): ~**63 MB** working set with an idle terminal, and ~**1.05 ms/frame** native UI redraw across 1,000 sessions.

## Repository Layout

- `cmd/carrel`: Desktop application entrypoint.
- `cmd/carrel-relay`: Self-hosted lightweight zero-trust WSS relay server.
- `internal/desktop`: MyGo native views, terminal lifecycle, background workers, file watchers, and UI tests.
- `internal/workspace`: Project, group, worktree, and session persistence with scoped file access.
- `internal/gitrepo`: Git subprocess wrapper, status/diff parsing, and commit graph layout.
- `internal/remote`: Noise IK E2EE remote protocol, tunnel managers, remote desktop client, and zero-dependency LAN fallback shell.
- `web/`: Modern responsive Web workbench (Vite 6 + React 19 + TypeScript + Tailwind CSS v4 + Framer Motion).
- `tools/icon`: Native MyGo vector icon generator and Windows `.syso` resource builder.

Workspace layout inspiration comes from [ZCode](https://github.com/zai-org/ZCode); all UI and code are independently implemented.
