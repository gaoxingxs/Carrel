# hosted-web-shell Specification

## Purpose

TBD - created by archiving change cloudflare-pages-web-shell. Update Purpose after archive.

## Requirements

### Requirement: Single-Origin Multi-Device SPA Connection and Switching
The mobile web client (`internal/remote/web`) SHALL decouple the active WebSocket endpoint from `location.origin` so a single hosted static origin (such as Cloudflare Pages) can manage, pair with, and switch between multiple desktop hosts without cross-origin page reloads.

#### Scenario: Pairing link specifies target endpoint in URL fragment
- **WHEN** the mobile web page opens with `#e=<encoded-endpoint>&k=<server-key>&c=<code>`
- **THEN** the client parses `e` as the target device endpoint and `k` / `c` as the host public key and pairing code, clears the URL fragment before connecting, and connects to `<ws-or-wss-endpoint>/ws`
- **AND** when `e` is absent, the client falls back to `location.origin` for backwards compatibility with desktop-embedded links.

#### Scenario: Switching devices in-place when active desktop is offline
- **WHEN** the user is on the hosted HTTPS web shell and selects a different paired `https://` desktop from the device selector (even if the previously selected desktop is disconnected)
- **THEN** the client tears down only the current WebSocket session, switches `activeDevice` and per-device `ViewState`, and opens a new Noise-encrypted WebSocket directly to the selected desktop without reloading or navigating away from the hosted origin.

#### Scenario: Mixed-content fallback for plain HTTP LAN devices
- **WHEN** the user is on an `https://` hosted web shell and selects or pastes a plain `http://` (non-localhost) LAN device
- **THEN** the client does not attempt a blocked `ws://` connection and instead offers a direct link/redirect to that device's desktop-embedded HTTP origin.

### Requirement: Offline Shell Precaching and Unified Multi-Host Push Routing
The Service Worker (`internal/remote/web/sw.js`) SHALL precache all core application modules for offline startup and route Web Push notification clicks to the matching paired host within the single hosted origin.

#### Scenario: Offline shell load when all desktops are unreachable
- **WHEN** the mobile browser opens the hosted PWA while the previously active desktop is offline
- **THEN** the Service Worker serves the complete cached shell (`index.html`, styles, and all required JS modules) so the user can immediately view and switch to another desktop.

#### Scenario: Notification click switches to target hostId
- **WHEN** the user taps a Web Push notification carrying a `hostId` (`h`) and session ID (`a`)
- **THEN** the hosted SPA locates the paired device matching `hostId`, switches to it if needed, and opens the target session.
