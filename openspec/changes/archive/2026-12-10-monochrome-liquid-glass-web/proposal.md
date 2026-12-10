# Proposal: Monochrome Default Theme & Modern Liquid Glass Web Client

## Why
1. Carrel's current default desktop and web theme relies on an indigo/blue-purple accent (`#6366F1` / `#4F46E5`) and cool-indigo dark grays, whereas the desired visual identity is a pure neutral monochrome high-contrast developer aesthetic (Vercel / Cursor style).
2. The existing mobile web client (`internal/remote/web`) was hand-built with raw HTML/CSS/Vanilla JS, native `<select>` controls, and unstyled `<dialog>` buttons. Now that the web client can be hosted independently on Cloudflare Pages as a single-origin multi-device entry point, rebuilding it as a modern responsive web app with Apple Liquid Glass materials and smooth spring motion will bring both mobile and browser desktop usage up to native-app quality.

## What Changes
1. **Desktop Default Monochrome Theme (`internal/desktop/colors.go`)**:
   - Replace Carrel's default `lightScales` and `darkScales` gray/primary tokens with pure neutral Zinc monochrome scales (`#09090B` / `#111113` / `#1C1C1F` / `#FAFAFA` in dark mode; `#FFFFFF` / `#F4F4F5` / `#18181B` in light mode) while keeping semantic status colors (emerald, amber, red) and existing optional color presets intact.
2. **Modern Responsive Web Client (`web/`)**:
   - Scaffold a standalone `web/` frontend using **Vite + React 19 + TypeScript + Tailwind CSS v4 + Framer Motion + Vaul + Lucide React + xterm.js**.
   - Reuse Carrel's existing Noise IK E2EE protocol, `DeviceDirectory`, `SessionClient`, `PhonePush`, and `files/1` + `git/1` Remote Inspector protocol over WebSocket.
   - Apply the **Monochrome × Apple Liquid Glass** visual language with smooth spring animations (`layoutId` sliding pills, iOS-style Vaul Bottom Sheets, smooth view transitions, collapsible tool-call animations).
   - Provide both a mobile-first layout (`< 768px`) and a responsive 3-pane desktop browser workbench (`>= 768px`) with built-in read-only Remote Inspector (`Files | Changes | Graph`).
3. **Cloudflare Pages Build & Deploy Integration (`scripts/`, `README.md`)**:
   - Update `scripts/deploy-pages.ps1` and `scripts/deploy-pages.sh` to build `web/` (`npm run build`) and deploy `web/dist` (including `_headers` and `sw.js`) to Cloudflare Pages.

## Non-Goals
- Removing or breaking the existing `internal/remote/web` embedded Go assets or Node protocol test fixtures (they remain intact as the zero-Node LAN fallback and protocol test suite).
- Changing the Noise IK wire protocol or adding any server-side backend to Cloudflare Pages.
