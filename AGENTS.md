# Carrel

- 使用 Go + MyGo **Native UI**；不使用 WebView、HTML 或 JavaScript 前端。唯一例外是手机/远端浏览器访问的页面（`web/`），它在浏览器里运行，桌面窗口不用它。
- 升级 MyGo 前，先确认项目当前依赖版本与目标版本，阅读官方仓库（https://github.com/egoist/mygo）从当前版本到目标版本之间所有版本的 CHANGELOG / Release Notes（包括中间版本）。列出 Breaking Changes，并结合项目实际代码逐项评估是否有破坏性影响，说明受影响的调用或功能、所需适配及验证方式；同时评估项目可用的新特性，以及可改善性能、资源占用、交互或简化实现的地方。评估需注明对应版本与来源；变更记录未说明的兼容性问题应查阅相关代码或文档，不能仅凭未列出 Breaking Changes 就认定兼容。完成评估后再实施升级。
- 手机/远端访问：统一维护在 `web/`（React + Vite + TypeScript），同时部署到 Cloudflare Workers（`.github/workflows/deploy-web.yml`）并经 `web/embed.go`（`go:embed all:dist`）编进 Go 二进制。局域网或用户自己的隧道直连，不经 Carrel 的中继；页面之后的一切走 Noise IK 加密（`flynn/noise` ↔ `web/src/core/noise.ts`），密钥在二维码链接的 `#` 片段里。Go 构建/测试前需先在 `web/` 执行 `npm run build` 生成 `web/dist`。
- 主目录 + 多个附加目录共同构成一个项目；界面避免重复标签和解释性文案。
- 文件系统和 Git 工作放到后台，UI 状态只能在主线程更新。
- 使用 MyGo 原生终端插件。保留真实终端行为，不以文本日志模拟终端。
- UI 用 `ui.NewTester` 验证交互和渲染；Windows 实机验证原生窗口、伪终端和进程退出。
- 网络搜索使用 web-search MCP；远程服务器使用 navop MCP；数据库使用 dbx MCP。浏览器操作使用 ego(lite)/browser-skill。操作完成关闭打开的窗口。
- 功能实现并完成必要验证后，由 Agent 自行判断是否需要提交相关改动；提交仅包含当前任务涉及的内容。
- 新提交附带 `Release-Note-zh` 和 `Release-Note-en` 尾注，各用一行说明真实变更；合并提交汇总该分支的变化。Release 按上次已发布版本生成中文在前、英文在后的说明，缺失译文会停止发布；历史提交的补译放在 `docs/release-notes/commits.json`。
- 不自动推送、删除用户项目文件或运行 Agent 任务。
