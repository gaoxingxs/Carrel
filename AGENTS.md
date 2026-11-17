# Carrel

- 使用 Go + MyGo **Native UI**，固定 MyGo v0.8.3；不使用 WebView、HTML 或 JavaScript 前端。唯一例外是手机访问的页面（`internal/remote/web`），它在手机浏览器里运行，桌面窗口不用它。
- 手机访问：局域网或用户自己的隧道，不经 Carrel 的中继。页面之后的一切走 Noise IK 加密（`flynn/noise` ↔ `web/noise.js`），密钥在二维码链接的 `#` 片段里；`web/crypto.js`、`web/xterm.js` 和 `web/xterm.css` 由 `internal/remote/webdeps` 构建（`npm ci && npm run build`），不手改。页面文件经 `go:embed` 编进二进制，改动后要重新编译才生效。
- 主目录 + 多个附加目录共同构成一个项目；界面避免重复标签和解释性文案。
- 文件系统和 Git 工作放到后台，UI 状态只能在主线程更新。
- 使用 MyGo 原生终端插件。保留真实终端行为，不以文本日志模拟终端。
- UI 用 `ui.NewTester` 验证交互和渲染；Windows 实机验证原生窗口、伪终端和进程退出。
- 网络搜索使用 web-search MCP；远程服务器使用 navop MCP；数据库使用 dbx MCP。浏览器操作使用 ego(lite)/browser-skill。操作完成关闭打开的窗口。
- 不自动提交、推送、删除用户项目文件或运行 Agent 任务。
