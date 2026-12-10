# Proposal: Cloudflare Pages Hosted Mobile Web Shell

## Why
Currently, the Carrel mobile web interface (`internal/remote/web`) is served directly from each desktop host's embedded HTTP server (`go:embed web`). Every paired desktop runs on a separate browser origin, and switching devices navigates the browser across origins via URL fragments (`#k=...&d=...`). When the currently opened desktop host disconnects, sleeps, or shuts down, the mobile page (and any installed PWA) loses its host and cannot even load the UI to switch to another already-paired desktop without manually opening that other desktop's address. It also fragments `localStorage` device directories, session view states, and Web Push subscriptions across multiple origins.

## What Changes
Adopt a **hybrid dual-mode** web architecture that hosts the static mobile web shell (`internal/remote/web`) on a fixed HTTPS origin (Cloudflare Pages, with support for self-hosted/custom Pages URLs) while preserving each desktop's embedded HTTP server as a fallback for plain `http://` LAN environments:

1. **Hosted Single-Origin SPA & Multi-Device Switching (`internal/remote/web/`)**:
   - Decouple the active WebSocket target endpoint from `location.origin` by tracking `activeDeviceId` in `localStorage` and deriving the WebSocket URL (`wss://<host>/ws` or `ws://<host>/ws`) from the selected `DeviceDirectory` entry.
   - Support switching between paired devices inside the SPA without cross-origin page reloads, isolating per-device `ViewState` by device identity.
   - Extend URL fragment parsing to accept an optional `e=<endpoint>` parameter (`https://<pages-domain>/#e=<wss-endpoint>&k=<key>&c=<code>`) while staying backwards-compatible with embedded links (`https://<desktop-host>/#k=...&c=...`).
   - Complete `sw.js` offline precaching for all core JS/CSS modules and unify Web Push subscription + notification routing (`hostId`) under the single hosted origin.
   - Add Cloudflare Pages deployment config (`_headers` security/CSP policy and automated static deploy workflow).

2. **Desktop Host Cross-Origin WebSocket Allowlist & Pairing Links (`internal/remote/`, `internal/desktop/`)**:
   - Extend `remote.Server.sameSite` in `internal/remote/web.go` with an explicit `allowedOrigins` allowlist (covering the configured hosted web shell origin(s) in addition to same-host origins) instead of wildcard `*`.
   - Extend `remote.ParsePairingLink` in `internal/remote/connections.go` to read the `e` fragment endpoint when present, validating `http(s)://` origins identically to direct links.
   - Update `internal/desktop/phone.go` to generate hosted pairing URLs when the desktop has an `https://` endpoint (Cloudflare Tunnel, Relay, or Tailscale HTTPS) and a hosted web origin is configured, while falling back to the embedded LAN URL for plain `http://` endpoints.

## Non-Goals
- Proxying or relaying user messages, terminal streams, or files through Cloudflare Pages/Workers (Cloudflare Pages serves static assets only; all traffic remains end-to-end Noise-encrypted directly between the browser and the desktop `/ws` endpoint).
- Replacing `http://` LAN access on hosted `https://` pages (browser mixed-content rules forbid `ws://` from `https://`, so plain LAN HTTP keeps using the desktop-embedded web server).
