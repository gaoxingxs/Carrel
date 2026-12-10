# Design: Monochrome Default Theme & Modern Liquid Glass Web Client

## 1. Unified Monochrome Palette (Desktop & Web)
- **Dark Mode (Default)**:
  - Canvas: `#09090B`, Surface: `#111113`, Elevated: `#18181B` / `#1C1C1F`, Hairline border: `rgba(255, 255, 255, 0.08)`
  - Text: Primary `#FAFAFA`, Muted `#A1A1AA`, Faint `#71717A`
  - Primary Accent: `#FAFAFA` with `#09090B` foreground ink (high-contrast monochrome)
- **Light Mode**:
  - Canvas: `#F4F4F5`, Surface: `#FFFFFF`, Elevated: `#E4E4E7`, Hairline border: `rgba(9, 9, 11, 0.08)`
  - Primary Accent: `#18181B` with `#FAFAFA` foreground ink
- **Semantic Status Only**: Emerald (`#10B981` / `#3DD68C`), Amber (`#F59E0B` / `#FFC53D`), Coral Red (`#EF4444` / `#EC5D5E`).

## 2. Apple Liquid Glass Material System (Web)
Applied strictly to floating chrome and interactive pills—never muddying code, diffs, or body text:
- `.liquid-glass`: `background: rgba(24, 24, 27, 0.56)` (light: `rgba(255, 255, 255, 0.68)`), `backdrop-filter: blur(24px) saturate(165%)`, specular top rim `inset 0 1px 0 rgba(255, 255, 255, 0.18)`, subtle outer border `1px solid rgba(255, 255, 255, 0.09)`, soft depth shadow.
- `.liquid-pill-active`: crisp `#FAFAFA` (light: `#18181B`) sliding pill with subtle glass specular highlight.

## 3. Motion & Animation Architecture (`framer-motion` + `vaul`)
- **Shared-Element Sliding Pills (`layoutId`)**:
  - Mobile floating bottom tabbar (`Sessions | Projects`)
  - Session header segmented control (`Chat | Terminal`)
  - Remote Inspector tab bar (`Files | Changes | Graph`)
  - Spring curve: `{ type: "spring", stiffness: 460, damping: 34, mass: 0.8 }` for snappy, zero-sluggishness feedback.
- **iOS Native-Feel Drawers (`vaul`)**:
  - Device Switcher Bottom Sheet (swipe-to-dismiss, spring detent)
  - Add Device (Paste link / QR scan) & New Session sheets
  - Mobile Remote Inspector drawer
- **Micro-Interactions**:
  - Smooth accordion height/opacity transitions on collapsible tool calls
  - Staggered subtle entrance on session list / Needs Attention cards
  - Respects `prefers-reduced-motion: reduce`.

## 4. `web/` Application Architecture
- `web/src/core/`: Thin TypeScript wrappers/bridge reusing Noise IK (`@noble/curves`, `@noble/ciphers`, `@noble/hashes`), WebSocket E2EE framing, `DeviceDirectory` (`carrel.devices` / `carrel.activeDevice`), and `files/1` + `git/1` inspector RPCs.
- `web/src/store/useCarrelStore.ts`: Zustand store holding active connection, paired devices, board/directory sessions, chat messages, terminal stream handlers, inspector state, and clean reset on in-place device switch.
- `web/src/components/`:
  - `DeviceSwitcherSheet.tsx` & `AddDeviceSheet.tsx`
  - `NewSessionSheet.tsx`
  - `SessionList.tsx` (Search + Needs Attention + Running & Recent + Projects view)
  - `SessionDetail.tsx` (Chat view with markdown/code/collapsible tool calls/question cards + xterm.js Terminal view with mobile shortcut keys)
  - `RemoteInspector.tsx` (`Files | Changes | Graph` with syntax-aware diff lines)
  - `ResponsiveWorkbench.tsx` (Mobile single-pane + floating tabbar `< 768px`; Desktop 3-pane workbench `>= 768px`).
- `web/public/_headers` & `web/public/manifest.json` & `web/public/sw.js`: Cloudflare Pages security headers and PWA support.
