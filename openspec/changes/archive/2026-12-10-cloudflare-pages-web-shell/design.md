# Design: Cloudflare Pages Hosted Mobile Web Shell

## 1. Architecture Overview (Hybrid Dual-Mode)

```
  ┌──────────────────────────────────────────────────────────────┐
  │  Mobile Browser / Single Installed PWA                       │
  │  Origin: https://carrel.pages.dev (or user custom Pages URL) │
  │  - Static assets only (zero backend, zero session data)      │
  │  - Single localStorage: carrel.devices + carrel.activeDevice │
  │  - Single Service Worker + unified Web Push subscription     │
  └───────────────┬──────────────────────────────┬───────────────┘
                  │ wss://host-a.../ws           │ wss://host-b.../ws
                  │ (Noise IK E2EE)              │ (Noise IK E2EE)
                  ▼                              ▼
        ┌───────────────────┐          ┌───────────────────┐
        │ Desktop A (Carrel)│          │ Desktop B (Carrel)│
        │ /ws Origin check  │          │ /ws Origin check  │
        └───────────────────┘          └───────────────────┘

  Fallback (plain LAN http:// without TLS):
  Mobile Browser ── http://192.168.1.x:port ──▶ Desktop embedded web server
```

## 2. URL & Pairing Format

### Hosted Pairing Link
When a desktop host has an `https://` endpoint (Cloudflare Tunnel, TLS Relay, or Tailscale HTTPS) and a hosted web shell URL is configured (defaulting to the official Cloudflare Pages URL, or user-customized in Settings, or blank to force embedded mode):
- Format: `<webShellOrigin>/#e=<urlEncodedEndpoint>&k=<base64urlPubKey>&c=<6digitCode>`
- Because `e`, `k`, and `c` live in the URL fragment (`#...`), the browser **never** transmits the endpoint, server key, or pairing code to Cloudflare Pages in HTTP requests.

### Embedded Fallback Link (Backwards-Compatible)
When the desktop only has a plain `http://` LAN address (or hosted web shell is disabled):
- Format: `<endpoint>/#k=<base64urlPubKey>&c=<6digitCode>`
- Both `internal/remote/web/devices.js` and `internal/remote/connections.go` (`ParsePairingLink`) MUST continue supporting both formats seamlessly:
  - If `e` is present in the fragment, `endpoint = deviceEndpoint(e)` (or `NormalizeEndpoint(e)`).
  - Otherwise, `endpoint = URL origin` of the link.

## 3. Single-Origin SPA State & Multi-Device Switching

### Device Selection & Storage (`internal/remote/web/devices.js`, `app.js`)
- `DeviceDirectory` stops assuming `this.origin` is the active device endpoint. Instead:
  - `carrel.devices` stores `{ v: 1, entries: [{ id, endpoint, key, name, lastUsed }] }`.
  - `carrel.activeDevice` stores the active device `id` (SHA-256 hex of its public key).
  - On startup, if the URL fragment specifies `e` and/or `k`, the matching device becomes active; otherwise the stored `carrel.activeDevice` (or most recently used entry) is selected.
- When connecting in `app.js`:
  - Derive the WebSocket URL from `activeEntry.endpoint`: replace `http:` -> `ws:`, `https:` -> `wss:`, append `/ws`.
  - Mixed-content guard: if `location.protocol === "https:"` and `activeEntry.endpoint.startsWith("http://")` (excluding `localhost`/`127.0.0.1`), surface an explicit actionable prompt offering to open that LAN address directly (`location.assign(navigation(...))`) instead of silently failing a blocked `ws://` call.
- Switching devices in `app.js`:
  - If the target device is reachable from the current origin (e.g., `wss://` from the hosted shell, or same-origin), call `leaveDevice()`, update `activeDevice`, switch `viewState = new ViewState(localStorage, target.key)`, re-render header/sidebar, and call `open()` in place—no page reload or cross-origin navigation.
  - Only fall back to cross-origin `navigateDevice()` when jumping from an embedded desktop page to another origin or when mixed-content rules require leaving `https://` for `http://`.

### Per-Device ViewState & Client Key
- `ViewState` already keys state by `serverKey` (`carrel.view.<serverKey>`), so multiple devices under the same hosted origin naturally keep independent open-session state without colliding.
- The browser's own Noise static keypair (`carrel.device`) stays in the single origin's `localStorage`, meaning one mobile browser identity can pair with Desktop A, Desktop B, and Desktop C cleanly.

## 4. Service Worker & Unified Web Push (`internal/remote/web/sw.js`, `push.js`)
- Update `SHELL_FILES` in `sw.js` to precache **all** static JS/CSS/manifest/icon assets required by `index.html` (including `client.js`, `crypto.js`, `detail.js`, `device-scan.js`, `devices.js`, `md.js`, `noise.js`, `notification.js`, `push.js`, `qr.js`, `session-client.js`, `status.js`, `submission.js`, `terminal-viewport.js`, `view-state.js`, `words.js`, `xterm.js`, `xterm.css`).
- Bump `SHELL_CACHE` version (e.g. `carrel-shell-v3`) so existing installs cleanly refresh.
- Because the hosted PWA lives on one origin, `PushManager.getSubscription()` yields one shared browser subscription. Whenever the user connects to any paired desktop with notifications enabled on that device, `PhonePush` syncs the subscription to that desktop. On `notificationclick`, `sw.js` passes `hostId` (`#h=<hostId>&a=<sessionId>...`), and `app.js` switches `activeDevice` to the matching host before opening the session.

## 5. Desktop Host Cross-Origin `/ws` Security (`internal/remote/web.go`, `internal/desktop/phone.go`)
- `Server` gains `allowedOrigins []string` (normalized `scheme://host[:port]` origins) alongside `hosts []string`.
- `sameSite(r *http.Request)` allows:
  1. Empty `Origin` (non-browser clients).
  2. Same-host origins (`s.allowedHost(u.Host)`), preserving embedded mode.
  3. Exact matches in `s.allowedOrigins` (e.g. `https://carrel.pages.dev` and any user-configured custom web shell origin).
- Wildcard `*` MUST NOT be allowed. Even when an `Origin` is allowlisted, Noise IK handshake + paired device key / 6-digit pairing code verification remains mandatory before any protocol message is accepted.
- In `internal/desktop`, add a `WebShellURL` setting (defaulting to the official hosted origin, editable for self-hosted Cloudflare Pages, or clearable to disable hosted links and use embedded mode only).

## 6. Cloudflare Pages Packaging & CSP
- Add `internal/remote/web/_headers` for Cloudflare Pages static deployment:
  - `Content-Security-Policy: default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' data:; manifest-src 'self'; connect-src 'self' wss: ws://localhost:* ws://127.0.0.1:*; base-uri 'none'; form-action 'none'; frame-ancestors 'none'`
  - `Referrer-Policy: no-referrer`, `X-Content-Type-Options: nosniff`
- Keep `internal/remote/web.go` omitting or serving `_headers` safely (only serving actual web assets, returning 404 for `_headers` on the embedded server).
- Add a GitHub Actions workflow (`.github/workflows/pages.yml` or documented `wrangler pages deploy internal/remote/web`) so the official static shell is built/published directly from `internal/remote/web` and users can fork/deploy their own copy with zero build complexity.
