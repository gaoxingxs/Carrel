## 1. Protocol & Desktop Host Support

- [x] 1.1 Extend `remote.Server` (`internal/remote/web.go`) with `SetAllowedOrigins` / `allowedOrigins` normalized matching in `sameSite(r)` (no wildcard `*`) and ensure `_headers` is not served by embedded `phoneAssets`.
- [x] 1.2 Extend `remote.ParsePairingLink` (`internal/remote/connections.go`) and `remote.Server.Link` helpers to support `#e=<endpoint>&k=<key>&c=<code>` alongside existing `#k=<key>&c=<code>`, with unit tests in `internal/remote/connections_test.go` and `internal/remote/remote_test.go`.
- [x] 1.3 Add configurable hosted web shell URL in desktop phone settings (`internal/desktop/phone.go` / `settings`) so `https://` endpoints (Tunnel / Relay / Tailscale) emit hosted pairing links by default while `http://` LAN endpoints fall back to embedded links, and register the configured origin on `remote.Server`.

## 2. Hosted Single-Origin Web Shell (`internal/remote/web`)

- [x] 2.1 Update `internal/remote/web/devices.js` (`DeviceDirectory`, `pairingLink`, `receive`, `navigation`) to parse optional `e` fragment endpoints, track `activeDevice`, and support multi-device entries under a single hosted origin.
- [x] 2.2 Update `internal/remote/web/app.js` to derive the WebSocket URL from the active device's `endpoint`, switch devices in-place via `leaveDevice()` + `open()` without cross-origin reload, handle mixed-content LAN fallback cleanly, and switch devices on `hostId` push notification clicks.
- [x] 2.3 Complete `SHELL_FILES` precaching in `internal/remote/web/sw.js` (and bump cache version) and verify `internal/remote/web_assets_test.go` and Node test fixtures (`internal/remote/testdata/*.mjs`) pass.

## 3. Cloudflare Pages Deployment & Verification

- [x] 3.1 Add `internal/remote/web/_headers` with strict CSP (`connect-src 'self' wss: ws://localhost:* ws://127.0.0.1:*`), `Referrer-Policy: no-referrer`, and `X-Content-Type-Options: nosniff`.
- [x] 3.2 Add one-command Cloudflare Pages deploy scripts (`scripts/deploy-pages.ps1` / `scripts/deploy-pages.sh`) and usage documentation in `README.md`.
- [x] 3.3 Run full Go + Node web tests (`go test -tags=mygo_nowebview ./internal/remote ./internal/desktop`) and `go vet`.
