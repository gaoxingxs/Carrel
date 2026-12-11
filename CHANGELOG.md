# 更新记录

## 0.11.2 · 2026-12-11

### 中文

- 对齐新版 `web/` 工作台与桌面端远程线协议（检查器 `token`、目录分页、聊天收发、终端流与操作签名），修复 Markdown 渲染 XSS、桌面/移动端同时挂载、StrictMode 配对参数丢失、设备公钥固定与摄像头流泄漏，并清理 `tsconfig.tsbuildinfo` 与 Wrangler 配置。
- 加固远端检查器安全性与健壮性：拦截非普通文件/Windows 保留设备名与 `.git` 元数据直接读取、限制每连接并发（上限 4）、脱敏宿主机路径错误、修复 UTF-8 截断误判与超大 Diff 截断、补齐 `files/1` 与 `git/1` 能力门控及通配符 Origin 拦截，并修复内置页 CSP 跨设备切换与连接前公钥校验。
- 修复桌面端远端工作台侧栏折叠会话泄漏、新建对话输入框失焦、检查器队列满卡死与空目录重复刷新、Windows 停止会话忙等与运行时从「关闭」切回背景模糊失效的问题，并补齐深浅色原生底色同步、按系统材质可用性控制半透明与侧栏/聊天实时状态响应式更新。

### English

- Aligned the new `web/` workbench with the desktop remote wire protocol (inspector tokens, directory pagination, chat/terminal streams, and signed operations), sanitized Markdown rendering against XSS, fixed dual desktop/mobile mounting, StrictMode pairing loss, TOFU device pinning, and camera leaks, and untracked `tsconfig.tsbuildinfo`.
- Hardened remote inspector security and reliability: rejected non-regular files, Windows reserved device names, and `.git` metadata reads; capped per-peer concurrency; sanitized host path errors; fixed UTF-8 probe truncation and >4 MiB diff truncation; gated `files/1` and `git/1` capabilities; rejected wildcard origins; and enforced pre-connect TOFU and CSP-safe switching.
- Fixed desktop remote workbench sidebar fold leakage, composer `TextArea` focus loss, stuck inspector loading states and 2-second empty-repo reload loops, Windows stop-session busy-spin, runtime Windows backdrop toggling from Off, `light-dark` window background sync, vibrancy-gated translucency, and sidebar/chat live status reactivity.

## 0.11.1 · 2026-12-10

### 中文

- 同步 Windows 11 DWM 系统亮暗主题源与隐藏标题栏窗口按钮配色，彻底修复系统浅色、应用深色时毛玻璃底材与右上角按钮错位的问题。
- 校准柔和（Mica Alt）与磨砂（Acrylic）半透明玻璃面纱，柔化浅色面板色阶（`#f5f5f7` / `#efeff2`），并为中间主面板、终端、代码编辑器、顶部激活标签与右侧检查器提供统一的半透明层次；同时收窄右侧与底部透底外边距。
- 修复深浅色切换时图标按钮、顶部激活标签底色与终端重建后中间面板不刷新的问题，提亮深色模式左侧栏文字与激活标签对比度。
- 收紧左侧面板滚动条至右边界并统一为会话行预留避让内边距，避免遮挡时间戳与计数；为侧栏聊天列表补齐原生逐行展开/折叠动画及展开后自动滚到底部。
- 为小尺寸应用图标（标题栏与任务栏）加入自适应线条锐化并拆分 48px 标题栏专用图标；在中英文 README 中补充一键部署到 Cloudflare 按钮与 `web/wrangler.jsonc` 配置。

### English

- Synced Windows 11 DWM light/dark theme source and hidden title bar caption buttons with the selected app theme, fixing light Mica/Acrylic bleed and dark window controls in dark mode.
- Refined Soft (Mica Alt) and Frosted (Acrylic) backdrop veils, softened the light surface palette (`#f5f5f7` / `#efeff2`), enabled cohesive translucent surfaces across the center panel, transparent terminals, code editor, active tab pill, and inspector, and tightened outer right/bottom margins.
- Fixed icon buttons, active tab styling, and replaced terminal views not updating across light/dark theme switches, and boosted dark mode sidebar text and opaque active-tab contrast.
- Tightened the left sidebar scrollbar to the right edge with unified row clearance so timestamps and counts are never overlapped, and added native row-by-row fold/unfold animations with automatic scroll-to-bottom for the Chats list.
- Added size-adaptive unsharp-mask line sharpening for small app icons plus dedicated 48px title bar icons, and added a one-click Deploy to Cloudflare button in `README.md` / `README.en.md` backed by `web/wrangler.jsonc`.

## 0.11.0 · 2026-12-10

### 中文

- 升级 MyGo 至 `v1.0.0-beta.10`，提升原生界面与终端运行稳定性。
- 桌面端远程设备工作台补齐与本地对等的交互体验，并新增只读远端检查器（Files / Changes / Graph）。
- 支持 Cloudflare Pages 托管固定 HTTPS 单源多设备 Web 入口，新增 `web/` 现代响应式极简黑白灰 × 液态玻璃工作台（Vite + React + Tailwind + Framer Motion + Vaul），并提供一键构建部署脚本 `scripts/deploy-pages.{ps1,sh}`。
- 将桌面端默认配色切换为极简中性黑白灰（保留设置内其他可选预设），新增左侧会话区与顶部标签栏系统级背景透明模糊（设置 → 外观，默认柔和 Mica / Tabbed，可切换磨砂 Acrylic 或关闭）。
- 将浅色应用图标（桌面端、macOS Asset Catalog、Web / PWA）背景替换为干净克制的柔白微渐变，完整保留主体插画与发色细节；同步重写 `README.md` 并新增英文版 `README.en.md` 双向语言切换。

### English

- Upgraded MyGo to `v1.0.0-beta.10` for improved native UI and terminal stability.
- Brought the desktop remote device workbench to parity with local sessions and added a read-only Remote Inspector (Files / Changes / Graph).
- Added Cloudflare Pages hosted single-origin HTTPS multi-device Web support along with a modern responsive Monochrome × Liquid Glass Web workbench in `web/` (Vite + React + Tailwind + Framer Motion + Vaul) and one-command deploy scripts (`scripts/deploy-pages.{ps1,sh}`).
- Switched Carrel's default desktop palette to pure neutral monochrome (retaining named presets in Settings) and added native OS backdrop blur behind the left sidebar and top tab bar (Settings → Appearance: Soft Mica/Tabbed default, Frosted Acrylic, or Off).
- Replaced the light app icon background across desktop, macOS Asset Catalog, and Web/PWA assets with a clean soft off-white gradient while preserving the original illustration untouched, and refreshed `README.md` alongside a new bilingual `README.en.md`.

## 0.10.2 · 2026-12-09

### 中文

- 升级 MyGo 至 `v1.0.0-beta.8`，修复终端视图重建后输出与中文输入上屏回显延迟、改进 Windows 输入法候选窗定位、修复滚轮延迟帧反向抖动并提升布局与列表渲染性能。
- 重构桌面右键与弹出菜单底座，消除悬停闪现主题色、快捷键提示变白以及删除等红色选项悬停变色的问题。
- 统一欢迎页与「开始会话」页面，采用与对话视图一致的无边框输入框卡片、单行 Agent 选择胶囊与快捷键提示，并支持回车直接发起会话。
- 修复新建对话页项目选择器的状态更新、无活跃会话时无法打开 Agent 看板，以及看板打开时侧栏「运行中」列表无法展开或收起的问题。
- 加固自定义中继（`carrel-relay`）安全性与性能：改用二进制分段传输 HTTP 请求体（消除 3–4 MiB 大包 Base64 膨胀断连）、保证桌面端 WebSocket 帧严格 FIFO 保序（避免 Noise IK 乱序断流），并补齐 SSRF/HTTPS 校验、服务端并发限流与慢请求超时保护（需同步更新 `carrel-relay` 服务端）。

### English

- Upgraded MyGo to `v1.0.0-beta.8`, fixing stalled terminal redraws and Chinese IME echo latency after view remounts, improving Windows IME candidate positioning, fixing backward wheel glide jitter on deferred frames, and speeding up layout and list rendering.
- Rebuilt desktop context and popover menus on unstyled menu bases to eliminate accent color hover flashes, white shortcut hints, and lost red danger styling.
- Unified the welcome screen and New conversation page with a borderless composer card matching the chat view, a single reactive agent selector row, Enter-to-submit, and shortcut hints.
- Fixed start-page project selector updates, opening the Agents board without an active session, and expanding or collapsing the sidebar running agents list while the board is open.
- Hardened custom relay (`carrel-relay`) security and performance with binary HTTP framing (fixing 3–4 MiB payload disconnects), strict FIFO desktop WebSocket writers (preserving Noise IK nonce ordering), SSRF/HTTPS validation, and server concurrency/rate limits (requires updating `carrel-relay` server together).

## 0.10.1 · 2026-12-09

### 中文

- 修复后台状态刷新时 Git 图谱滚轮距离不一致、无法向上滚动的问题。
- 将侧边栏「聊天」并入项目列表的滚动流，紧接项目内容显示，不再固定在侧边栏底部，并移除多余分隔线。
- 设备切换改为与侧边栏一致的无边框样式，用图标区分本机和远程设备，悬停显示完整名称。
- 修复终端关闭后残留标签、项目菜单抖动和文字闪烁；过滤未变化的非加载中终端标题，减少重复界面刷新。

### English

- Fixed inconsistent Git graph wheel distances and blocked upward scrolling during background state updates.
- Moved the sidebar Chats section into the project list's scroll flow directly after projects instead of pinning it to the footer, and removed the extra divider.
- Matched the device switcher to the borderless sidebar style, distinguished local and remote devices with icons, and showed the full name on hover.
- Fixed retained tabs after terminal closure, project menu movement and text flicker, and filtered unchanged non-spinner terminal titles to avoid repeated workspace refreshes.

## 0.10.0 · 2026-12-08

### 中文

- 升级至 MyGo 1.0.0-beta.6，将桌面界面迁移为响应式保留模式，适配聊天、编辑器、文件和 Git 面板、任务板、用量统计与设置。
- 保留主题切换和状态更新时的输入焦点、草稿、选区与列表滚动位置；修正终端快捷键优先级，以及窗口最小化和首次发现会话时的状态更新。
- 将侧边栏「聊天」移至项目列表下方，统一标题、折叠按钮与加号启动行为。
- Linux 最低图形库要求改为 GTK 4.14；CI 和发布构建使用 Ubuntu 24.04，并校验 DEB/RPM 的依赖声明。桌面端继续使用原生 UI。

### English

- Upgraded to MyGo 1.0.0-beta.6 and migrated the desktop to retained reactive UI across chat, editors, file and Git panels, tasks, usage, and settings.
- Preserved input focus, drafts, selections, and list scroll positions during theme and state updates; fixed terminal shortcut priority and state updates while minimized or discovering a session for the first time.
- Moved sidebar Chats below Projects with consistent headings, fold controls, and add-button behavior.
- Raised the Linux graphics library requirement to GTK 4.14; CI and release builds now use Ubuntu 24.04 and verify DEB/RPM dependency metadata. The desktop continues to use native UI.

## 0.9.1 · 2026-12-06

### 中文

- 替换应用图标为新版深浅色图标：macOS 支持静态 `Assets.car` 与运行时 Dock 深浅色图标切换，Windows / Linux 支持任务栏与标题栏随主题自动切换图标，桌面端应用内品牌图标与手机端 PWA 图标同步适配深浅色模式。
- 修复自定义 WSS 中继客户端在服务端完成会话注册前提前回调就绪导致的竞态问题，在报告就绪前先完成一次 WebSocket `Ping/Pong` 握手确认。

### English

- Replaced app icons with new light and dark workbench artwork, adding macOS static `Assets.car` and runtime Dock light/dark switching, Windows/Linux theme-aware taskbar and title bar icons, theme-aware in-app marks, and mobile PWA light/dark icon support.
- Fixed a startup race in the custom WSS relay client by waiting for an initial WebSocket ping/pong round-trip before reporting ready.

## 0.9.0 · 2026-12-06

### 中文

- 新增自建轻量级零信任 WSS 中继服务（`carrel-relay`），通过单条出站 WebSocket 控制连接同时复用手机端 HTTP 页面与端到端加密的 `/ws` 流量，解决国内环境下 Tailscale / Cloudflare Tunnel 延迟高的问题。
- 在桌面端 **设置 → 设备访问** 中集成「自定义中继（Custom Relay）」隧道选项，支持配置中继地址、系统加密保存访问令牌及断线自动重连，并随 Release 自动产出全平台（Windows / macOS / Linux）预编译的 `carrel-relay` 二进制。
- 修复手机端 Codex 会话发送消息偶发 `stale_or_unsupported_target` 以及终端视图无法加载的问题：将无项目通用聊天纳入手机目录、等待目录就绪后再替换看板、自动跟随会话 ID 重绑并拦截缺失 `runId` 的请求。

### English

- Added a lightweight, zero-trust self-hosted WSS relay (`carrel-relay`) that multiplexes mobile HTTP assets and end-to-end encrypted `/ws` traffic over a single outbound WebSocket control connection for low-latency remote access.
- Integrated "Custom Relay" into desktop Settings → Phone Access with OS-protected token storage and automatic reconnection, and included prebuilt `carrel-relay` binaries for Windows, macOS, and Linux in Release artifacts.
- Fixed mobile Codex `stale_or_unsupported_target` errors and blank terminal views by exposing general chat sessions in the phone directory, waiting for directory readiness before replacing the board, following rebound session IDs, and guarding requests missing `runId`.

## 0.8.0 · 2026-12-04

### 中文

- 项目列表新增分组功能，支持创建/编辑/删除分组、折叠展开、拖拽归组与排序，以及通过右键菜单或项目弹窗管理分组。
- 将运行中的 Agent 从顶栏标签左侧移至侧边栏项目上方独立区块，支持折叠、展示运行与等待计数，并可一键进入 Agent 总览看板。
- 新增无项目通用聊天，工作目录位于 Carrel 数据目录下的 `chats` 文件夹，支持自动发现对话记录、恢复历史会话与独立侧栏区块展示。
- 侧边栏左上角搜索上方新增「开始会话」入口与独立新对话页面，支持可选项目（默认无项目）、Agent 快捷选择与多行初始提示词输入。
- 修复普通终端快照在关闭或停止后出现在左侧消息列表的问题，同时保留远程端终端历史访问能力。

### English

- Added collapsible project groups in the sidebar with drag-and-drop assignment and reordering, context-menu actions, and group selection in the project dialog.
- Moved running agents out of the tab bar into a dedicated collapsible section above Projects in the sidebar, with status badges and quick access to the Agents overview board.
- Added projectless general chats stored in Carrel's data directory (`chats`), complete with automatic transcript discovery, history resumption, and a dedicated sidebar section.
- Added a top-left "New conversation" entry above Search that opens a dedicated new-conversation page with optional project selection, quick agent chips, and a multi-line prompt composer.
- Hid plain terminal snapshots from the desktop sidebar conversation list whether running or stopped, while keeping remote directory history intact.

## 0.7.1 · 2026-12-03

### 中文

- 修复关闭文件预览弹窗时（尤其是亮色模式下）整屏闪烁一下的问题。
- 修复终端中跨行折断的文件路径在 Ctrl+点击仅命中片段时无法打开完整文件（含行列号）的问题。
- 修复 Chat 视图与 Markdown 预览中点击 `file://`、`:行号`、`#L行号` 或盘符路径链接时在 Windows 下误打开资源管理器目录的问题。
- 修复 Markdown 文件预览视图中行内代码与代码块未使用已配置等宽字体的问题。

### English

- Fixed a full-window flash when closing the file preview popup, most noticeable in light mode.
- Reconstructed hard-wrapped file paths across terminal lines so Ctrl+click opens the full file and line/column even when only a fragment is matched.
- Fixed clicking `file://`, `:line`, `#Lline`, and Windows drive path links in Chat and Markdown views so they open the file at the target line instead of opening Explorer.
- Applied the configured monospace font to inline code and code blocks in Markdown file previews.

## 0.7.0 · 2026-12-03

### 中文

- 将 MyGo 升级至 v0.11.1，使用 `SplitGap` 简化分栏间距布局，为文件编辑器启用自动缩进识别（`IndentDetect`），并在 Markdown 预览中支持折叠显示 Front Matter。
- 桌面端与手机端新增连续性过渡动画：手机端支持卡片展开详情页、底栏共享拉伸胶囊、项目导航与弹窗自触发按钮展开；桌面端支持检查器方向切页、缩略图展开灯箱、命令面板与搜索筛选位置过渡、总览卡片展开舞台及待办/变更列表重排，并统一减弱动态效果降级。
- 优化亮暗色三层表面层次、主色与焦点对比、对话输入框与弹窗顶栏细节，并修正右上角每日用量图标的尺寸与垂直对齐。

### English

- Upgraded MyGo to v0.11.1, adopted `SplitGap` for split-pane spacing, enabled automatic indentation detection (`IndentDetect`) in the file editor, and added collapsible Front Matter rendering in Markdown previews.
- Added continuous transitions across desktop and mobile views, including card-to-detail expansion, shared tab-bar pill motion, project navigation, trigger-anchored dialogs, directional inspector switching, origin-anchored lightbox zoom, animated command palette/search filtering, overview card-to-stage expansion, and task/change list reordering with reduced-motion fallbacks.
- Refined light and dark three-tier surface hierarchy, accent and focus contrast, chat composer and full-message dialog styling, and fixed the daily usage toolbar icon's optical size and vertical alignment.

## 0.6.0 · 2026-12-02

### 中文

- 手机对话支持 Markdown 表格；宽表格可以在消息内横向滚动。
- 修复手机软键盘点发送后只换行的问题。对于已绑定会话记录的 CLI，Carrel 确认消息已写入记录后才清空草稿；无法确认时保留草稿供核对。
- 修复手机终端删字后继续输入时，已删除的文字再次出现的问题。

### English

- Mobile chat now renders Markdown tables. Wide tables scroll horizontally within the message.
- Fixed the mobile keyboard's Send action inserting a newline. For CLIs with a bound transcript, Carrel clears the draft once the message is recorded and keeps it for review if delivery is uncertain.
- Fixed deleted text reappearing when typing in the mobile terminal.

## 0.5.1 · 2026-12-02

### 中文

- 修复 CodeBuddy CLI 完成一轮任务后，桌面和手机可能各收到两条「已完成」提醒的问题。紧接着提交的新任务仍会单独提醒。
- 设置新增「关于」页面，可以查看当前版本、手动检查正式版更新，并打开 GitHub 仓库、发行记录和问题反馈。
- Chat 和文件编辑器的右键菜单及内置控件跟随界面语言，即时切换中英文。
- 有子会话的会话在鼠标悬停时显示展开或收起按钮，同级的 Agent 图标和会话标题保持对齐。

### English

- Fixed duplicate desktop and phone completion alerts after a CodeBuddy CLI turn. A follow-up task still receives its own completion alert.
- Added an About page in Settings with the current version, an on-demand update check, and links to the GitHub repository, releases, and issue tracker.
- Chat and file editor context menus and built-in controls now switch languages with the interface.
- Sessions with children show the expand or collapse control on hover, keeping agent icons and session titles aligned.

## 0.5.0 — 2026-12-01

变更范围：`v0.3.1` → `v0.5.0`。

### 中文

- 优化桌面每帧渲染：跳过无变化的手机看板同步、缓存帧内索引、虚拟化工作树列表，并将 Shell 加载放到后台、合并频繁的 Agent 扫描请求。
- 手机聊天改为增量更新，减少无变化时的页面重建；优化静态资源压缩、离线页面外壳缓存、通知跳转和终端触控。
- 在电脑前台查看或回答会话时，抑制对应手机提醒，支持分屏并取消尚未发送的重复通知。
- 修复桌面最小化后手机活动摘要未刷新，后续回复与摘要清除也能及时同步。
- 统一桌面与手机的靛蓝配色，打磨亮暗主题、侧边栏选中态、聊天工具时间线、跳至最新按钮、手机按压反馈和浮层。
- 改善弹窗回车提交、字号与国际化一致性，以及手机安全区和无障碍体验。

### English

- Optimize desktop frame rendering by skipping unchanged phone board updates, caching per-frame lookups, virtualizing worktree lists, loading shells in the background, and coalescing agent scans.
- Update mobile chat incrementally to avoid rebuilding unchanged pages; improve asset compression, offline app-shell caching, notification routing, and terminal touch handling.
- Suppress matching phone reminders while viewing or answering a session on desktop, including split panes, and cancel queued duplicate alerts.
- Keep mobile activity summaries current while the desktop is minimized, including later replies and cleared summaries.
- Unify desktop and mobile indigo palettes and refine light/dark surfaces, active sidebar indicators, chat tool timelines, jump-to-latest controls, mobile press feedback, and overlays.
- Improve Enter-to-submit dialogs, font and translation consistency, mobile safe areas, and accessibility.

### 性能与验证边界

发布流程沿用五个原生平台目标，每个目标只构建一次并记录安装包大小、1000 会话 UI 和稳定状态变更列表基准。本次运行时优化以减少重复计算、分配和页面重建为目标；同机前后对比及 Windows 原生窗口、PTY、Chat 切换和退出验证结果见 [0.5.0 发布验证](docs/release-0.5.0.md)。

macOS 继续使用临时签名，未做 Apple 公证。真实手机 Web Push 和设备差异仍按 [通知文档](docs/phone-notifications.md) 验收。

## 0.3.1 — 2026-12-01

变更范围：`v0.2.0` → `v0.3.1`。`v0.3.0` 的首次多平台构建未通过发布校验，没有发布 Release。

### 中文

- 桌面和手机支持跨设备会话访问；改善手机消息发送、终端滚动、状态显示和断线后的视图恢复。
- 新增 OpenCode、Antigravity Chat 适配和 Antigravity 每日用量仪表盘；统一 Agent 能力接入。
- 完善 iPhone Web Push，支持通知管理、测试发送、按设备免打扰和可靠推送队列。
- 修复长对话滚动定位、重复任务会话和已移除 Antigravity 会话重新出现的问题。
- 统一搜索框、放大 Windows 图标、同步手机终端配色，改善终端性能与图片缓存。
- 修复 Linux/macOS 终端身份识别及默认 Shell 重启，避免停止超时和重启命令被设置覆盖。
- 修复 Linux 字体导致的 Agent 卡片底部跳动，补齐 Linux 原生图标校验和工作树导航测试。
- 自动发布 Windows amd64、Linux amd64/arm64、macOS Intel/Apple Silicon 包及统一 SHA-256 校验文件；发布说明自动包含上次发布以来的中英文变更。

### English

- Add cross-device session access on desktop and mobile; improve mobile message delivery, terminal scrolling, status display, and view recovery after disconnection.
- Add OpenCode and Antigravity Chat adapters and an Antigravity daily usage dashboard; unify capability-based agent integration.
- Improve iPhone Web Push with notification controls, test messages, per-device suppression, and a reliable delivery queue.
- Fix long-conversation scroll positioning, duplicate task sessions, and removed Antigravity sessions reappearing.
- Unify search fields, enlarge Windows icons, synchronize mobile terminal colors, and improve terminal performance and image caching.
- Fix Linux/macOS terminal identification and default shell restarts to prevent stop timeouts and changed settings from replacing the original command.
- Keep Agent card footers stable with Linux fonts and complete Linux icon validation and worktree navigation tests.
- Automate Windows amd64, Linux amd64/arm64, and macOS Intel/Apple Silicon packages with combined SHA-256 checksums and bilingual notes covering changes since the previous release.

### 兼容性与验证边界

桌面继续使用 Go + MyGo Native UI；本次发布自动化不新增应用常驻进程。终端身份识别复用现有后台监控，仅在首次匹配子进程时读取其标识；默认 Shell 命令在创建时保存。各目标运行完整测试、打包校验与现有 UI 基准，性能结果保存在 Actions diagnostics 中。

macOS 包使用临时签名，尚未经过 Apple 公证；真实 iPhone Web Push 的设备验收仍见 [通知文档](docs/phone-notifications.md)。安装包、校验和及完整逐提交双语说明见 [v0.3.1 Release](https://github.com/gaoxingxs/Carrel/releases/tag/v0.3.1)。

## 0.2.0 — 2026-11-26

Carrel 首个 GitHub 发布版本，按当前主分支已合入的提交整理。桌面继续使用 Go + MyGo Native UI，各 Agent 通过原有 CLI 运行。

### 对话与 Agent

- Claude Code、Codex、Pi、CodeBuddy Code 支持 Chat / Terminal 双视图，共用原终端与会话；修复 Codex 并发终端的会话匹配及自动关联。
- Chat 支持 Esc 中止任务、上下方向键回看输入历史，以及斜杠命令、模型与思考等级选择、可识别问卷的原生交互。
- 对话、侧栏和快捷搜索支持完整消息及工具输入输出搜索，可直达命中位置。
- “阅读全文”默认渲染 Markdown 消息和 Markdown 文件输出，支持源码切换、完整复制、表格、代码块及相对链接。
- Chat 展示持久化的 Agent 错误；仅出现在终端的已识别 CLI 错误也会提示，避免界面仍像正常等待。
- Agent 看板显示实时活动、需要处理的状态与会话分支；支持 herdr-core 子终端层级和 Agent 原生子智能体的只读 Chat。

### Git、工作树与任务

- 变更面板按冲突、已暂存、未暂存和未跟踪分组，支持目录／列表切换、路径过滤及批量暂存操作；暂存区和工作区显示各自的真实差异。
- 提交信息框改为按需展开，关闭时保留草稿；支持提交已暂存内容、调用已安装 Agent 生成提交信息，以及推送当前分支。
- 工作树可按项目创建、切换与管理；改进游离工作树移除、残留目录处理及未合并修改的保护。
- 四象限待办支持项目搜索、独立工作树执行、运行进展与等待状态、结果检查及工作树合并预览；合并冲突可继续处理或中止。

### 手机访问、文件与设置

- 手机通过局域网或用户自己的隧道访问，配对后使用 Noise IK 加密；新增 Cloudflare Tunnel 与 Microsoft Dev Tunnels 集成。
- 改进手机和桌面的 Agent 状态同步、终端尺寸协调及连接回收。
- 本地用量统计覆盖六个默认智能体，支持 Token、缓存、费用估算及项目／模型筛选，后台增量索引。
- 文件支持原生编辑、Markdown 预览、内容搜索及使用系统默认应用打开；统一数据目录支持配置、会话记录与工作树迁移。
- 更新折叠 C 图标、Windows 通知图标、界面文字缩放、菜单与侧栏交互，并在系统退出时保留未保存文件的恢复副本。

### 下载与兼容性

- `carrel-setup-0.2.0-amd64.exe`：Windows amd64 安装包，按用户安装。
- `Carrel-0.2.0-windows-amd64.zip`：Windows amd64 便携包，完整解压后运行 `Carrel.exe`。
- `SHA256SUMS.txt`：以上两个文件的 SHA-256 校验值。
- 本版提供 Windows 10/11 amd64 成品。Agent CLI 及其登录配置由用户自行安装；herdr-core 为可选终端后端。
- OpenCode、Antigravity CLI 和自定义 Agent 使用原生终端；Chat 对未识别的 CLI 交互保留 Terminal 入口。Git 尚不提供块／行暂存和三方冲突编辑器。

### 性能与验证

桌面无 WebView；会话、文件、差异与图谱使用可见行绘制，文件和 Git 操作在后台执行。变更分组复用缓存，错误提示复用现有终端探测；本次发布整理和版本更新不新增常驻进程或轮询。验证记录与本机性能样本见 [0.2.0 发布验收](docs/release-0.2.0.md)。
