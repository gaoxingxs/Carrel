# Phone terminal sizing

Interactive phone views of a herdr-core terminal keep a readable default
font (13px) and request the columns and rows that fit their viewport.
The CLI redraws at that size, and the desktop temporarily shows the same
narrow grid. No extra CLI process is started.

The desktop connection retains its latest window dimensions while a phone
holds the size. Desktop keyboard input, committed IME text, and clipboard
paste reclaim those dimensions before input. Native repaint, composition
preedit, and automatic terminal replies do not claim a size. A phone input
carries its measured dimensions and the view applies them before delivering
the input, even if they equal its last request. Leaving the terminal, hiding
the page, closing the connection, changing the device to watch-only, or ending the terminal
releases the size. If several phone views are open, the last one to request
a size controls it; releasing that view restores the previous view, then
the desktop. Desktop input clears older phone claims, so late closes cannot
revive them; those views may claim again on their next input. A silently
lost connection is released by the existing 60-second connection idle timeout.
Ordinary disconnects release immediately
when the server detects them.

Watch-only devices never acquire a size. They fit the existing grid for
reading. The local terminal backend continues to use its existing wrapped
text view on the phone.

Viewport and font changes are measured using xterm's fit addon. On a touch
device, keyboard-only height changes hold the unobstructed terminal height
from the first animation frame. The local viewport follows the cursor;
dragging or selecting allows reading without being pulled back. Width
changes (including rotation) refit. This also handles browsers whose layout
viewport shrinks with the keyboard. Browser viewport heuristics still need
physical iOS/Android validation, including floating keyboards and split view.

Keyboard and loading performance (2026-11-29): caret and IME coordinates are
written only on their input elements, rather than inherited custom properties
on every terminal cell. Scroll/composition updates share one animation-frame
callback; geometry is read before scroll/style writes, and unchanged styles are
not written again. Held keyboard heights reuse the measured terminal grid.
Rotation, font changes, server grid changes and a new renderer invalidate it.
The keyboard still clips the full-height grid locally without resizing the CLI.

Terminal resources now load alongside the encrypted subscription. Public static
assets are gzip-compressed once per process at BestSpeed, with a shared immutable
cache; requests perform no compression. Content-based ETags and `no-cache`
revalidation reuse unchanged bytes while detecting application updates. Raw and
gzip responses have separate strong ETags and `Vary: Accept-Encoding`. This does
not cache or compress encrypted session traffic.

Before/after ego measurements at 390×844 with 4× CPU throttling:

- At 200,000 bytes/s and 80 ms latency, opening the history terminal fell from
  3.37 s to 1.37 s. The terminal module fell from 345,937 to 108,358 payload bytes;
  reload transferred only revalidation headers rather than the module body.
- Three simulated keyboard open/close cycles (108 frames, 300 colored history
  lines) made 108 → 0 fit-addon measurements and 211 → 109 caret sync calls.
  Browser script time was 344 → 255 ms. The measured frame p95 remained about
  53 ms in this throttled desktop environment; this is not a physical-phone FPS
  claim. Both runs sent zero keyboard-driven PTY resizes and held a 50×44 grid.
- Chinese IME preedit stayed inside the visible terminal; commit delivered once.
  Rotation refit to 114×16; font enlargement and watch-only mode also passed.
  Actual iOS/Android keyboard animation performance still needs device validation.

The remote regression suite covers compression equivalence, negotiation,
revalidation/changed assets, HEAD, stale-run message protection, terminal order,
touch behavior, held-grid measurement reuse and unchanged caret writes.

The input helper and IME preedit are constrained to the visible terminal
area, including while another viewer owns a wider grid. This is a DOM/CSS
adapter over standard xterm, without modifying its composition parser or
adding Ovis's dependency patch. The pinned xterm 6.0.0 adapter uses its
internal `coreService.onUserInput` event to forward only user input. The
desktop already supplies automatic terminal replies. The adapter regression
test must pass before changing xterm versions.

Layout requests are merged over 80ms and duplicate dimensions are skipped. No polling is
added. The server bounds the requested grid to 2–500 columns and 1–200 rows,
and queues only the latest pending size per phone. Incoming output and size
messages retain their order even while xterm's asynchronous writes finish.
Unchanged inputs from the current owner skip native resize and core resize.
Input dimensions travel in the existing input frame, with no extra network
round trip. The viewport adapter coalesces render work with animation frames.

Borrowed design references:

- [Ovis keyboard grid](https://github.com/devswha/ovis/blob/main/src/lib/keyboard.ts)
- [Ovis IME bounds and reclaim](https://github.com/devswha/ovis/blob/main/src/lib/useTerminalMount.ts)
- [tmux latest/ignore-size policies](https://github.com/tmux/tmux/blob/master/tmux.1)

Output flow control and a separate line-input mode are separate follow-ups;
this change implements keyboard stability, input takeover and IME bounds.

Validation:

- `go test ./internal/remote` covers invalid sizes, terminal identity,
  switching views, hidden pages, disconnects, terminal exit, and permission
  changes over the real encrypted WebSocket protocol.
- `TestPhoneSizeRestoresLatestDesktop` uses MyGo's native `ui.NewTester` to
  check that a desktop repaint cannot steal the phone's size and that late
  closes cannot override a newer view.
- `TestPhoneSizeDesktopInput` exercises native IME commit, Escape, automatic
  replies, phone reclaim, and stale close. Encrypted WebSocket tests hold a
  resize in flight to verify input waits, reject input when resize fails,
  and cover ended terminals and non-resizable text views.
- With `CARREL_TEST_HC=1` and `MYGO_GHOSTTY_VT` set,
  `TestPhoneSizeCoreProcess` starts an isolated shell, checks real core/PTY
  dimensions through portrait, landscape, and restore, then removes it.
- Browser verification covered 320px, 390px, and 430px portrait widths,
  844px landscape, a reduced keyboard viewport, font changes, and read-only
  mode. These were Chromium viewport simulations; physical iOS/Android
  devices have not been tested.
- Follow-up browser validation: a 390px viewport stayed at 50×44 when
  reduced from 844px to 480px and restored, with no keyboard-driven resize
  request. CDP IME preedit and Chinese commit kept scrollLeft=0, including
  a foreign 180-column grid with its cursor at column 120. Committing input
  reclaimed 50 columns. 320/390/430px and 844px landscape, paste, and
  watch-only scaling also passed. `testdata/terminal.html` is the isolated
  fixture; it never starts an agent or sends input to a real session.

Initial Windows validation on 2026-11-25: the phone tests, native size tests, real
core/ConPTY size test, `go vet`, and `go tool mygo build -skip-installer`
passed. The isolated native window smoke test confirmed PTY round trips,
updates while minimized, and process exit. The full suite had five desktop
background-work timeouts; three passed when rerun alone. The remaining
`TestChatNativePTYRoundTrip` and `TestChatNativePTYQuestionnaire` failures
also reproduced at `chat_test.go:503` using an overlay of the pre-change Go
sources. They remain outside this sizing change.

Follow-up verification on 2026-11-25: `go test ./internal/remote
./internal/hc`, native phone/input/paste/paint tests, the real core size test,
`go vet ./...`, and the final Windows build passed. The native window smoke
confirmed visibility, PTY input/output and process exit. The complete suite
finished in 254 seconds for desktop; only the same two baseline Chat tests
failed at `chat_test.go:503`. All other packages passed. Browser test pages
and the local fixture server were closed after verification.

Touch/history and conversation follow-up (2026-11-28): xterm 6's virtual
viewport handles wheels but does not handle touch drags. The phone adapter
now translates single-finger vertical drags into local normal-buffer
scrollback, including the portion of the grid clipped by the soft keyboard.
Full-screen programs receive xterm's existing wheel protocol; watch-only
devices never send that input. Horizontal drags, multi-touch, and terminal
selection are left alone. A completed drag does not focus the terminal.
New output preserves the reading position in both xterm and text views.

The conversation shows the current work duration from the board's existing
`since` timestamp, plus working, finished, waiting and error states. The
one-second clock updates only the visible conversation's status text; it
does not rebuild messages, move the reading position, or send requests.
It stops when the view is hidden, disconnected, closed, or no longer working.
Seen errors remain visible. The compact transcript reader now preserves
provider error records for Codex, Claude Code, Pi and CodeBuddy Code, with
partial replies retained before their error.

Regression coverage includes touch accumulation, keyboard clipping,
read-only history, gesture cancellation, listener disposal, elapsed-time
boundaries, timer lifetime, and delivery of a partial reply plus error over
the encrypted connection. Browser checks at 320/390/430px covered touch
scrolling, output arriving while reading, a held 50×44 grid at a reduced
keyboard viewport, full-screen SGR wheel input, and zero read-only input.
Conversation timing and error rendering were also checked in Chromium;
physical iOS/Android testing remains outstanding.

Mobile reliability follow-up (2026-11-28): the conversation composer sends a
complete `submit` request. The host uses the registered Input payload and settle
rules, waits for the CLI input to settle, and rechecks process identity, input
ownership and device permission before Enter. Drafts survive failed writes and
navigation. A cancelled paste can be submitted on an explicit retry without
pasting it twice. Direct terminal keys continue to use the original input path.

The server retains up to 256 small submission receipts keyed by device and
random request token. A reconnect queries the receipt rather than resending the
message; missing receipts require the person to inspect the terminal. A `sent`
receipt for a message with a bound conversation confirms the CLI recorded the
message after the paste. If the record is missing after eight seconds or the
connection drops after Enter, the phone keeps the draft for review. For shells,
slash commands and sessions without a bound transcript, the receipt confirms
dispatch of Enter. Drafts and pending tokens are
saved per origin, target key and session before sending. Reloading queries the
saved receipt; it does not replay the message. See [cross-device sessions](cross-device-sessions.md)
for device switching, lifecycle operations, notification routing and validation limits.

Conversation subscriptions recheck the current transcript identity every three
seconds. The compact reader checks file identity, modification time and bounded
head/boundary fingerprints before appending; replacement, truncation and same-size
rewrite reset the displayed entries. Reads retain the 2 MiB tail/300 entry opening
limit. Current CLI diagnostics use the adapter on the existing one-second view
poll, only for visible phones, and are cleared when input or process identity
changes. They stop the phone's work timer without fabricating transcript entries.

Terminal loading now catches CSS/module failures, times out after 15 seconds,
releases its stream and exposes a retry button. A retry bypasses the browser's
cached failed module import. Output accumulated during loading is capped at
4 MiB of base64 data and released on failure. Generated xterm assets are unchanged.

Phone request repair (2026-11-29): the conversation composer now uses the same
target binding as terminal requests. A modern `submit` carries `hostId`,
`serverEpoch` and the view's `runId`; previously it omitted the first two and
was rejected as `stale_or_unsupported_target`. The sender preserves an old or
explicitly empty run instead of redirecting the message to a replacement
process. Chat and terminal capabilities remain independently negotiated.

Terminal errors now distinguish stylesheet failure, script failure (including
the browser's error), loading timeout and display-buffer exhaustion. Validation
covered the remote Go suite, Windows build, and ego at 390×844: Chinese messages
delivered once with no replay after refresh, real core Shell input/output,
stopped history, and recovery after deliberately blocking CSS and module loads.
The reported persistent failure on the physical phone was not reproduced in
Chromium or by loading the installed app's terminal over LAN HTTP; the phone's
browser/version and specific failure remain needed to identify that cause.

Terminal colors (2026-11-28): the encrypted board includes the desktop terminal's
default foreground/background, cursor, selection, 16 ANSI colors and minimum
contrast. The phone uses these as one palette, including IME preedit. The page's
controls still follow the phone's system appearance. Thus a light desktop
terminal also stays light on a dark phone: explicit CLI backgrounds cannot be
reliably recolored independently of the program. RGB and indexed colors in the
output stream remain intact. Desktop palette changes propagate to open details;
clients connected to an older host fall back to the phone's current appearance.
The theme is cached on the native main thread and sent with existing board
updates, with no new polling or per-frame color encoding. Tests cover palette
equality, theme-only board updates, unchanged-board allocations and encrypted
delivery. Chromium mobile emulation covers opposite device/desktop appearances,
live theme changes, ANSI colors, explicit input backgrounds and IME colors.
