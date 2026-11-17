# Roadmap

Goal: a public release. Windows first; the code stays compatible with macOS. herdr-core is optional and offered when missing.

## Performance budget

| Measure | Budget |
| --- | --- |
| Launch to interactive window | ≤ 1 s, shell startup excluded |
| Idle | 0% CPU, no frame requests, no disk writes |
| Go runtime memory, one terminal | ≤ 40 MB (`goSysBytes` in the smoke report) |
| Working set, one terminal | Recorded per machine; it is mostly the GPU driver |
| Redraw, 1000 sessions | ≤ 2 ms |
| Typing latency vs. a bare ConPTY | ≤ +5 ms |

## 1. Rock-solid

Measured 2026-11-11 on the development machine: redraw with 1000 sessions 0.51–0.56 ms and 7.6 KB per frame (was 1.6–1.9 ms and 1 MB); idle CPU 0 with no terminal open; working set 89 MB with one terminal (Go heap 19 MB; the rest is the native window, GPU and fonts) and 103 MB with this user's real transcript catalog. The CI workflow is written but has not run yet.

- [x] Root paths compared in canonical form (8.3 short names, symlinks)
- [x] A corrupt `workspace.json` is set aside; the app still opens
- [x] Sessions whose provider transcript is gone leave the list; their snapshots are deleted
- [x] Orphaned snapshots and runtime files are removed at startup
- [x] Saves coalesced; nothing written while idle or during a split drag
- [x] File-watch refresh has a maximum wait under continuous writes
- [x] Catalog rereads only what changed in an active transcript
- [x] `--project` passed to an already-running instance opens that project
- [x] Typing no longer reorders the session list
- [x] Platform fonts, shortcuts and path comparison for macOS; cross-vetted for macOS
- [x] Ctrl+C reaches local terminals
- [x] No shell outlives the window: Carrel runs in a Windows job that ends its local terminals' programs when it exits, also when killed. MyGo only hangs up a closed terminal, and kills a program that ignores it 2 s later from this process: one quitting sooner, or closing a terminal still starting, left PowerShell running (53 found here, all from test runs). The core server, and the editors and file manager opened from the title bar, leave the job. Tests remove the core terminals they make
- [x] Sidebar redraw without per-session allocations
- [ ] CI green on Windows and macOS (workflow written, not yet run)
- [x] Memory profiled: the working set budget replaced by what the app controls

Memory, 2026-11-11, Intel integrated graphics: working set 96 MB with one terminal. Go's runtime holds 34 MB, of which about 6 MB is live (glyph atlas, GPU command buffers, UI nodes, file watches); the rest of the working set is the Intel graphics driver (igc64.dll, igd10um64xe.dll) and system libraries that MyGo's GPU rendering loads. GOGC=50 and GOMEMLIMIT=32MiB left the working set unchanged and GOGC=50 cost 55% more CPU, so the runtime keeps its defaults. The smoke test now reports Go's share and writes `heap.pprof`.

## 2. Agent workflow

- [x] Native worktree selector: create new/existing branch, discover external checkouts, persist selection, route files/Git/terminal environments, follow session checkout, and explicitly remove clean managed checkouts while preserving branch/history. No per-worktree daemon or dependency scan. See [design and validation](docs/worktrees.md).
- [ ] CoW/reflink checkout acceleration, dependency setup and sharing (platform-specific evaluation required)

OSC 7501 reaches herdr-core through Windows ConPTY, and the core answers the capability query, so Claude Code reports its states there. A local terminal cannot answer that query (MyGo exposes no OSC 7501), so local agents show only bells and desktop notifications.

- [x] Agent status: working, blocked, done (OSC 7501 via herdr-core; OSC 9/777 and bell locally)
- [x] Notification and badge when a background agent needs input or finishes
- [x] Review an agent's changes from its session
- [x] Several agents side by side
- [x] Pi sessions indexed and resumed (`~/.pi/agent/sessions`, `PI_CODING_AGENT_DIR`), as Codex and Claude Code
- [x] CodeBuddy Code sessions indexed and resumed (`~/.codebuddy/projects`, `CODEBUDDY_CONFIG_DIR`); a session that only ran a slash command is not listed
- [x] Antigravity CLI conversations indexed and resumed (`agy --conversation`) from its index, `~/.gemini/antigravity-cli/cache/conversation_metadata.json`; its SQLite databases are only stat'ed. A conversation the index has yet to list comes from its transcript and the folder it was last opened from
- [x] Session names follow the agent: the title set with /rename or /name, else Claude Code's own title (ai-title), else a summary, else the first message; a name given in Carrel stays
- [x] Each project lists its five latest sessions, those running and the one in front; "show more" lists the rest, a search all matches
- [x] Files and changes open editable: a code editor, and a side-by-side diff whose new side is the file; Ctrl+S saves, asks before overwriting what an agent wrote since, and keeps unsaved edits across navigation. A change opens with one Git process instead of two in sequence (≈260 → ≈135 ms here)
- [x] Agents offered: Claude Code, Codex, Antigravity CLI (`agy`, replacing Gemini CLI, whose sessions still resume), CodeBuddy Code (`cbc`), Pi and OpenCode. CodeBuddy reports no OSC 7501 states yet: an agent that reports none is Working while it turns a spinner (braille) before its terminal title and Finished once it stops, as CodeBuddy does for a turn, waiting for approval included; a bell mid-turn still asks for the person
- [x] One session per conversation: Claude Code, CodeBuddy and Pi start with `--session-id`, so the conversation found running is the one its transcript lists; a found agent binds to its transcript though other agents of its kind run in the folder, unless they are unbound too; a restarted session stays the same session; an agent going on with an earlier conversation it does not name (Codex and Antigravity take no new ID: `-c`, `resume --last`, a picker) is bound to the one it writes to; placeholders of agents whose transcripts are read go once their agents end. A transcript's session is its first, not a subagent's
- [x] Each agent's command line is set in Settings (`codex --yolo`); its arguments go before the project's folders and what a session adds, and resuming keeps them
- [x] Agents tab (Ctrl+Shift+A): every agent running, across projects, as cards grouped by Needs you, Working and Idle, filtered by group; a card brings its terminal forward. The board does not mark what is behind it as seen
- [x] Phone access, first stage: Settings → Phone access turns on a server (port 7391, off by default, nothing listening while off) that phones on this network or behind the person's own tunnel open; a QR code pairs them. After Ovis's relay: the link's fragment, which browsers never send, carries Carrel's key and a code of six digits (ten minutes, five tries; twenty failures in ten minutes pause pairing for ten); everything past the page goes through Noise IK (`flynn/noise` here, `web/noise.js` on the phone over @noble), so plain HTTP on a shared network shows nothing to whoever listens; a device comes back by its own key, and Remove closes its connections at once. Requests only come from this computer, private networks and tailnets, under an address, this computer's names, a `*.ts.net` name or the tunnel's; WebSockets only from those origins. The phone shows the Agents board, live, in light and dark. Measured 2026-11-16: syncing the board adds 0.14 ms to a frame with 100 agents running (13 allocations), nothing while off
- [x] Phone access, second stage: a card opens the agent. Conversation: read from the transcript of Claude Code, Codex, Pi and CodeBuddy (`agents.ReadConversation`): the person's messages, the agent's in a little Markdown built as DOM nodes, and each run of tools folded into a line that unfolds; the last 2 MB opens it (300 entries), then what is appended, the file's size checked each second while shown. Terminal: a herdr-core terminal in xterm.js 6.0.0 (loaded only then), watched as an observer (`hc.Client.Watch`, `observe` with `resize_notifications`), so the phone never sets its size, the desktop's own size scaled to the width, a tap to read it at 12 px across; a terminal of this app as the last 60 lines of its text, read every 2 s while shown and just after typing. Answering: keys (1 2 3, Enter, Esc, arrows that repeat, Tab, Shift+Tab, Ctrl+C) typed into the terminal through `Terminal.Send`, and a message pasted (`Terminal.Paste`, bracketed when the program asks) with Enter a moment after, for local and herdr-core terminals alike. An agent with no transcript (Antigravity, OpenCode, one not yet bound) opens on its terminal. A pairing link opened in a page already open reloads it with the new key
- [x] Phone access, third stage. Watch-only devices: a phone pairs to answer or to watch, as Settings says when it shows the code (another role, another code), and each device's role changes in its row, at once on its connections; the server refuses a watcher's typing, the page shows it neither keys nor message box nor choices. Approvals as buttons: the menu at the end of an agent's screen (`remote.ParsePrompt`: options 1, 2, … and the question above them, Claude Code's boxed one and Codex's alike, none when the menu is history) shows as buttons on its card and over its view; an answer carries the menu's fingerprint and is typed only while the screen still shows that menu. Push alerts, where the page is on HTTPS (a tunnel; on an iPhone, added to the Home Screen): Web Push encrypted to the browser (RFC 8291, checked against its example) and signed with Carrel's VAPID key (RFC 8292), sent when an agent comes to need the person while the window is not in front and no phone has the page in front; its buttons, the menu's first and last choices, open the page and answer as above. A subscription the browser dropped (404, 410) is forgotten; the last failure shows in the device's row. Alerts go through the browser's push service (Apple's for Safari, Google's for Chrome), which a network that blocks it does not reach
- [ ] Phone access, later: a live view of a local terminal waits on MyGo (its pty is internal and a Mirror shares the view's change marks)
- [ ] Phone access in the real window: the Windows Firewall prompt on first use, the board while the window is minimized, a real phone on Wi-Fi and through Tailscale

## 3. Polish, UX and interaction

- [x] First run: add a project, detect installed CLIs, offer herdr-core
- [x] Command palette and keyboard-first navigation (tabs, sessions, panels)
- [x] Settings page: font, theme, shell, agent defaults, terminal backend
- [x] Light and dark themes
- [x] Palette after Tern: blue-black ground, terminal one tile lighter, white hairlines, one cyan accent
- [x] Interface and terminal fonts chosen in Settings; Segoe UI Variable by default on Windows, YaHei UI behind it for Chinese
- [x] Open the project in File Explorer, VS Code, Cursor, Windsurf or Windows Terminal from the title bar; which and in what order is set in Settings
- [x] An image pasted into a terminal is saved as a PNG and its path pasted, as agent CLIs attach it; copied files paste as paths
- [x] File panel: new file or folder where the person is (nested paths make their folders), and from a row's menu rename (F2), move to the Recycle Bin (Delete), open a terminal there, open with the system app, show in File Explorer, copy the path; open tabs follow a rename and close with a delete
- [x] File icons after Winc's (Apache-2.0, see NOTICE): a line mark for the kind alone, languages as their letters (TS, PY, GO, RS…), each kind in a color of its own on either theme; folders open and close
- [x] Scroll bars 4 DIPs wide and faint; lists keep the buttons at the end of their rows clear of them
- [x] Every empty, loading and error state designed
- [x] Visual pass: two rows of chrome, command search in the title bar, tabs with the actions of the one in front, a ring on a pane whose agent waits (as cmux), neutral layered palette
- [x] Motion: hovers fade, the tab and panel marks slide, tabs grow in and collapse out, dialogs and the palette rise in, the center crossfades to a preview. At rest nothing moves, so the window draws no frames; only an agent's mark moves while it works or waits (see below). Measured 2026-11-12: redraw with 1000 sessions unchanged (0.44–0.56 ms); working set +3 MB (97 → 100 MB), Go runtime unchanged
- [x] Second visual pass, after herdr: the panels are cards on a ground, the dividers unseen until hovered; the tabs (terminals and files) moved into the title bar, the command search behind an icon; sessions take one line; the file panel switches by icons and ends in a branch line (branch, ↑↓, changed files), which replaced the status bar; messages show as toasts
- [x] Files open in tabs or over the window, as Settings says; auto save as typing pauses (a file an agent wrote meanwhile waits for the person); word wrap. A diff page leaves without crossfading: MyGo 0.8.3 repaints its fading copy with a divider that reads an expired element, and panics
- [x] Faster at rest and under an agent, measured 2026-11-12: redraw with 1000 sessions 0.25 ms, 133 allocations (was 0.47–0.52 ms, 233); the session order is checked, not re-sorted, each frame; the commit graph (`git log --topo-order`, slow on large repositories) is read only while it shows, not on each refresh, which the watcher runs every 2 s under an agent; the window opens on the ground of its theme
- [x] Third pass: cards closer (5 DIPs apart, 6 from the window's edge) with translucent edges, the dividers unseen also while dragged; projects reorder by dragging their headers; a folded project shows its agents at work, and plainly those waiting on the person, whose sessions are also tinted; the agents' own marks (Claude, OpenAI, Gemini, OpenCode, Pi); an agent's mark is drawn centered and moves: an arc turns while it works, a halo swells while it waits. The marks paint themselves again in steps, about 15 a second, without building the view, and only while shown: about 0.4 ms of CPU a second in the headless renderer with one agent at work, none at rest; redraw with 1000 sessions 0.25 ms, 138 allocations
- [x] Changes by folder or as a list, remembered, for the working tree, an agent's session and a commit; the working tree / session switch restyled as a segmented control; a commit in the graph opens its message, author and files, each to a read-only diff from its first parent
- [x] The open-with arrow opens its menu on a click (it opened only on a right-click)
- [x] Terminals are no agent's children: Carrel drops the variables an agent passes to its programs (`CLAUDECODE`, `CLAUDE_CODE_CHILD_SESSION`, …), and clears them in core terminals, whose server may have been started from an agent's session. Claude Code keeps no transcript of a child session, so its conversations had no title and could not be resumed. Until a transcript is found, a conversation takes its name from the title the agent gives the terminal. A core terminal started before this keeps the marks in its shell until it is closed
- [x] English and Simplified Chinese, chosen in Settings; English by default. The text is written in English and `internal/i18n` holds the Chinese; a test finds every text translated by a literal and checks the catalog has it
- [x] Sessions removed from the list (their terminal ends, their snapshot goes); a conversation stays away until its agent writes to it again
- [x] Changes and Graph in a folder that is no repository show the repositories right under it, one level down, to choose from
- [x] The file panel unfolds the main folder only at first; extra folders stay folded until opened
- [x] Split with one terminal opens a new one beside it; the split button shows whenever a terminal is in front
- [x] The first screen's agents start in the project at a click
- [x] Agents see the theme: they ask the terminal its background (OSC 11) to choose light or dark colors. herdr-core answered with its own dark one (#282c34), so a light window got dark diffs and blocks; it is now told the theme's colors as a terminal starts and as Carrel attaches, again when the theme changes. A local terminal's query is lost in MyGo's ConPTY (its VT answers it, measured through a Conn), so terminals also get COLORFGBG, which Pi and others read instead
- [x] Letter spacing in Settings (80–130% of the font's advance; glyphs keep their size)
- [x] herdr-core in Settings: where new terminals run (herdr-core or this app), the server's version, terminals and uptime, its place; update, restart (asked first: it ends the programs in all its terminals), show in folder; when missing, the install command for this system and a one-click install
- [x] Markdown files show as they read (images beside them, links to headings, pages and files), the source a click away; the choice holds for the next files
- [x] Open with: Winc (its own icon, through `--launcher`); apps of one's own (program, arguments, main folder only), each app taking a picture: an image, an .ico, or a program or shortcut whose icon shows
- [x] The chevron before a project folds it and leaves the selection; the rest of the header selects

## 4. Release

- [ ] Versioning and changelog
- [x] Named Carrel (was AgentDesk): the first launch moves `%APPDATA%/AgentDesk` into `%APPDATA%/Carrel`, over what a launch made while AgentDesk still ran, and waits while it runs; terminals AgentDesk left in herdr-core take Carrel's labels and come back. An AgentDesk install stays until uninstalled: the identifier is now `dev.carrel.app`
- [x] Installer: per-user NSIS (5.2 MB), checked by `scripts/verify-installer.ps1`: install, run, uninstall, nothing left
- [ ] Publisher and license in `mygo.json`
- [ ] Code signing: Windows certificate; Apple Developer ID and notarization for macOS
- [ ] Auto-update
- [ ] Release CI
- [ ] Opt-in crash reports
