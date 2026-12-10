## 1. Desktop Default Monochrome Theme

- [x] 1.1 Update `lightScales` and `darkScales` in `internal/desktop/colors.go` to pure neutral Zinc monochrome scales (removing indigo/blue-purple from the default Carrel palette) and verify desktop theme tests pass.

## 2. Modern `web/` Frontend Scaffold & Protocol Core

- [x] 2.1 Initialize `web/` with Vite 6, React 19, TypeScript, Tailwind CSS v4, `framer-motion`, `vaul`, `lucide-react`, `zustand`, `@xterm/xterm`, `@xterm/addon-fit`, `@noble/curves`, `@noble/ciphers`, `@noble/hashes`, and `marked`.
- [x] 2.2 Implement `web/src/core/` (Noise IK handshake & framed transport, `DeviceDirectory` with `#e=&k=&c=` hosted pairing links, WebSocket session/directory/chat/terminal/inspector RPC client) and Zustand store (`web/src/store/useCarrelStore.ts`).

## 3. Monochrome × Liquid Glass UI & Smooth Animations

- [x] 3.1 Build Liquid Glass & monochrome design tokens in `web/src/index.css` (dark + light support, specular rim highlights, `prefers-reduced-motion` support).
- [x] 3.2 Build mobile & desktop responsive UI components (`ResponsiveWorkbench`, `DeviceSwitcherSheet`, `AddDeviceSheet`, `NewSessionSheet`, `SessionList`, `SessionDetail` with Chat + Terminal + mobile keybar, and `RemoteInspector` with Files/Changes/Graph).
- [x] 3.3 Add PWA assets (`web/public/_headers`, `manifest.json`, `sw.js`, icons copied from `internal/remote/web/`).

## 4. Build, Deployment Scripts & Verification

- [x] 4.1 Update `scripts/deploy-pages.ps1`, `scripts/deploy-pages.sh`, and `README.md` to build `web/` and deploy `web/dist` to Cloudflare Pages.
- [x] 4.2 Run `npm run build` & `tsc --noEmit` in `web/`, plus Go tests (`go test -tags=mygo_nowebview ./internal/desktop -run 'Test.*Theme|Test.*Palette|TestAddButton|TestPhone'`).
