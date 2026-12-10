# cross-origin-ws-auth Specification

## Purpose

TBD - created by archiving change cloudflare-pages-web-shell. Update Purpose after archive.

## Requirements

### Requirement: Explicit Origin Allowlist for Cross-Origin WebSocket Handshakes
`remote.Server` (`internal/remote/web.go`) SHALL restrict `/ws` WebSocket upgrades to same-host origins and explicitly configured allowed web shell origins, rejecting arbitrary third-party origins and wildcard `*`.

#### Scenario: Allowlisted hosted web shell connects to `/ws`
- **WHEN** a browser on an explicitly allowlisted origin (e.g. the configured Cloudflare Pages URL) initiates a `/ws` WebSocket upgrade over a valid peer/tunnel connection
- **THEN** `sameSite` permits the upgrade and enforces the standard Noise IK handshake and device pairing/authorization checks.

#### Scenario: Unlisted third-party origin is rejected
- **WHEN** a browser on an unlisted third-party origin attempts to open `/ws`
- **THEN** `sameSite` rejects the WebSocket upgrade with HTTP 403 Forbidden before any Noise handshake occurs.

### Requirement: Hybrid Pairing URL Generation and Fragment Endpoint Parsing
`remote.ParsePairingLink` (`internal/remote/connections.go`) and desktop pairing link generation (`internal/desktop/phone.go`) SHALL support hosted pairing links carrying `#e=<endpoint>&k=<key>&c=<code>` for `https://` remote endpoints while preserving embedded links for plain `http://` LAN endpoints.

#### Scenario: Desktop generates hosted link for HTTPS tunnel/relay endpoint
- **WHEN** remote access exposes an `https://` endpoint and a hosted web shell URL is configured
- **THEN** the desktop pairing QR code and copied pairing link target `<webShellOrigin>/#e=<endpoint>&k=<key>&c=<code>`.

#### Scenario: Desktop falls back to embedded link for plain HTTP LAN endpoint
- **WHEN** remote access only has a plain `http://` LAN address or the hosted web shell URL is cleared
- **THEN** the desktop generates the embedded link `<endpoint>/#k=<key>&c=<code>` and `ParsePairingLink` accepts both formats identically.
