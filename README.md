<p align="right">
  <strong>简体中文</strong> | <a href="README.en.md">English</a>
</p>

# Carrel

一个使用 **Go + MyGo v1.0 Native UI** 开发的 Agent CLI 桌面工作台。窗口、文件树、Git 面板、弹窗与终端均由原生 UI 渲染，无需 WebView 或嵌入式浏览器；同时提供端到端加密的多设备远程协作与现代 Web 工作台。

![原生工作台](docs/images/native-workspace.png)

## 安装与使用

从 [GitHub Releases](https://github.com/gaoxingxs/Carrel/releases/latest) 选择对应系统与架构的安装包：
- **Windows (amd64)**：用户级安装包或便携 ZIP，完整解压后运行 `Carrel.exe`（需保留同目录终端库与资源）。
- **Linux (amd64 / arm64)**：tar.gz、DEB 或 RPM，需安装 **GTK 4.14+**（基于 Ubuntu 24.04 构建）。
- **macOS (Intel / Apple Silicon, 13.0+)**：从 DMG 将 `Carrel.app` 拖入 Applications（当前为 ad-hoc 签名，尚未配置 Apple 公证）。

「设置 → 关于」可查看当前版本、后台检查最新正式版（遵循系统/环境变量代理，空闲时不轮询），并直达 GitHub、更新记录与问题反馈。包格式与发布说明见 [发布流程](docs/releases.md)，完整变更见 [更新记录](CHANGELOG.md)。

### 快速上手

1. 首次打开按引导添加项目（主目录，可附加多个目录），并可一键安装 [herdr-core](https://github.com/herdrdev/herdr-core)。
2. 点击侧栏顶部「开始会话」或按 `Ctrl+Shift+T` 新建终端，直接运行 `claude`、`codex` 等；也支持启动 Claude Code、Codex、Antigravity CLI、CodeBuddy Code、Pi、OpenCode 或自定义程序，或发起不绑定项目的**通用聊天**。
3. 右侧检查器可浏览文件、查看变更差异与提交图谱；「此会话」过滤仅展示当前 Agent 启动后的改动。命令面板（`Ctrl+Shift+P` / `⌘K`）可快速跳转所有命令、会话、标签与项目。

> 各 Agent 直接复用本机安装的 CLI 与已有配置，Carrel 不会代为安装 CLI 或填写凭据。附加目录会自动传递给 Claude/Codex（`--add-dir`）与 Gemini（`--include-directories`），所有进程均会收到 `CARREL_PROJECT_ROOT` 与 `CARREL_EXTRA_DIRS` 环境变量。在终端内直接启动的 CLI 也会被自动识别并加入会话列表。

## 核心特性

- **极简黑白灰原生界面与透明模糊**：默认采用高对比中性单色主题（设置中仍提供多套可选配色），支持左侧会话栏与顶部标签栏的系统级透明模糊（设置 → 外观 → 窗口背景模糊：默认柔和 Mica / Tabbed，可切换磨砂 Acrylic 或关闭，自动适配深浅色与系统降低透明度设置）。
- **Chat / Terminal 双视图**：Claude Code、Codex、Pi、CodeBuddy Code、Antigravity CLI 与 OpenCode 会话支持原生对话与终端无缝切换。CLI 继续在原终端运行，Chat 直接读取持久化记录；支持内联全文搜索（`Ctrl+F` / `⌘F`，详见 [全文搜索](docs/search.md)）、右侧提问导航、可折叠工具输出与交互式问卷作答（详见 [Chat 视图](docs/chat.md) 与 [能力表](docs/agent-adapters.md)）。
- **项目分组、通用聊天与运行中看板**：侧栏支持可折叠项目分组（拖拽归组与排序）、顶部独立的「运行中 Agent」区块与总览看板，以及存于数据目录 `chats/` 的无项目通用聊天。
- **Git 工作树与完整变更管理**：支持创建、切换、发现外部 worktree 及安全清理（详见 [工作树说明](docs/worktrees.md)）；变更面板按冲突 / 已暂存 / 未暂存 / 未跟踪分组，支持目录树切换、路径过滤、批量暂存与差异预览，可调用 Agent 单次生成提交信息，并在图谱工具栏安全推送分支（详见 [Git 操作](docs/git-actions.md)）。
- **Tasks 四象限待办**：`Ctrl+Shift+D` / `⌘D` 打开待办面板，支持拖拽调整象限、搜索与一键为任务创建独立工作树并交由指定 Agent 执行（详见 [待办说明](docs/tasks.md)）。
- **Usage 用量与每日仪表盘**：侧栏「用量」离线统计 6 个默认 Agent 的 Token、缓存命中率与费用趋势（详见 [用量统计](docs/usage.md)）；顶栏「每日用量」仪表盘提供按天 / 模型 / 会话下钻与本地额度采样（详见 [Antigravity 用量说明](docs/antigravity-usage.md)）。
- **herdr-core 持久终端与子 Agent 树**：本机安装 `herdr-core`（`hc` 在 PATH 中）时，关闭窗口仅分离进程，重开即恢复画面与会话；支持右键启动子 Agent 与自动折叠展示 `hc run --bg` 子会话树（详见 [子 Agent 说明](docs/subagents.md)）。未安装时回退至本机 ConPTY / PTY。
- **多设备远程协同与现代 Web 工作台**：
  - 在「设置 → 设备访问」开启后，支持局域网、手动隧道、Cloudflare Tunnel、Microsoft Dev Tunnels 及自建轻量零信任 WSS 中继（`carrel-relay`，预编译二进制随 Release 发布），详见 [远程隧道说明](docs/phone-tunnels.md)。
  - 所有远程流量均通过 **Noise IK 端到端加密**。桌面端侧栏设备切换器可直接接入远程 Carrel 桌面端，同步查看对话/终端与只读文件/Git 检查器。
  - 仓库内置现代响应式 Web 工作台（`web/`，极简黑白灰 × 液态玻璃，支持手机单栏与桌面浏览器三栏），可一键部署到 Cloudflare 作为固定 HTTPS 入口统一切换多台桌面设备（纯局域网 `http://` 自动回退至零依赖内嵌页 `internal/remote/web`）：

[![Deploy to Cloudflare](https://deploy.workers.cloudflare.com/button)](https://deploy.workers.cloudflare.com/?url=https://github.com/gaoxingxs/Carrel/tree/main/web)

或通过命令行脚本直接部署到 Cloudflare Pages：

```powershell
# Windows PowerShell（需 Node.js 20+，首次运行将引导登录 Cloudflare）
.\scripts\deploy-pages.ps1 -ProjectName carrel-web
```

```bash
# macOS / Linux
./scripts/deploy-pages.sh carrel-web
```

部署完成后，将输出的 `https://<项目名>.<子域>.workers.dev`（一键部署）或 `https://<项目名>.pages.dev`（命令行部署）填入「设置 → 设备访问 → 托管 Web 入口」，桌面端会自动将其加入 `/ws` Origin 白名单并生成多设备配对链接。

## 快捷键

Windows / Linux 使用 `Ctrl+Shift`，macOS 使用 `⌘`；终端内单独的 `Ctrl` 组合键完整留给终端程序（如 `Ctrl+R`）。

| Windows / Linux | macOS | 功能 |
| --- | --- | --- |
| `Ctrl+Shift+P` | `⌘K` | 命令面板：命令、会话、标签与项目 |
| `Ctrl+Shift+T` | `⌘T` | 新建终端 |
| `Ctrl+Shift+N` | `⌘N` | 工作树管理 |
| `Ctrl+Shift+O` | `⌘O` | 添加项目 |
| `Ctrl+Shift+W` | `⌘W` | 关闭当前标签 |
| `Ctrl+Shift+D` | `⌘D` | Tasks 待办面板 |
| `Ctrl+Tab` / `Ctrl+Shift+Tab` | 同左 | 切换标签 |
| `Ctrl+Alt+1…9` | `⌘1…9` | 切换到第 N 个标签 |
| `Ctrl+Shift+J` | `⌘J` | 跳转到下一个需要确认的 Agent |
| `Ctrl+Shift+\` | `⌘\` | 左右分屏 |
| `Ctrl+Shift+B` | `⌘B` | 专注模式 |
| `Ctrl+Shift+R` | `⌘R` | 刷新文件与 Git 状态 |
| `Ctrl+,` | `⌘,` | 设置 |
| `Ctrl+Shift+C` / `Ctrl+Shift+V` | `⌘C` / `⌘V` | 终端复制 / 粘贴 |
| `Ctrl+滚轮` | `⌘+触控板缩放` | 缩放终端字号 |

## 开发与构建

桌面端构建需要 **Go 1.27.3+** 与 Git，无需 npm、Node、CGO 或 WebView2（仅在构建现代 Web 端 `web/` 时需要 Node.js 20+）。

```powershell
$env:GOFLAGS = '-tags=mygo_nowebview'
go tool mygo dev
go tool mygo build -skip-installer
```

`go tool mygo` 会自动下载并校验终端动态库并放入产物目录（普通 `go build` 不会准备该动态库）。Windows 图标与版本资源位于根目录 `carrel_windows_*.syso`，修改 `mygo.json` 或图标后运行 `go run ./tools/icon -syso` 重新生成。

```powershell
# 指定项目与独立数据目录
.\dist\windows-amd64\Carrel.exe --project D:\code\my-project --data D:\carrel-data

# 常规测试与静态检查
go test -tags=mygo_nowebview ./cmd/... ./internal/... ./tools/...
go vet -tags=mygo_nowebview ./cmd/... ./internal/... ./tools/...

# 现代 Web 工作台本地开发与构建
cd web && npm install && npm run dev
```

## 数据、隐私与资源开销

- 默认数据位于 `%APPDATA%/Carrel`（其他平台为 `os.UserConfigDir()`），包含 `workspace.json`、`history/*.vt`、`chats/` 与 `worktrees/`，可在「设置 → 通用 → 数据目录」安全迁移（详见 [数据目录与迁移](docs/data-directory.md)）。
- 关机或注销时未保存的编辑会自动备份至 `recovery/<时间-批次>/`，下次启动提示手动核对恢复。
- 文件树按展开按需加载，事件 450 ms 合并防抖；Git 查询 12 秒超时、上限 4 MB；单终端滚动历史上限约 2 MB，最多并发 16 个活跃会话。
- Windows / AMD Ryzen 5 5600H 实测：单空闲终端工作集约 **63 MB**，1000 会话原生 UI 重绘约 **1.05 ms/帧**。

## 代码结构

- `cmd/carrel`：桌面端入口。
- `cmd/carrel-relay`：自建轻量级零信任 WSS 中继服务。
- `internal/desktop`：MyGo 原生视图、终端生命周期、后台任务、文件监听与交互测试。
- `internal/workspace`：项目、分组、工作树、会话模型持久化与受限文件访问。
- `internal/gitrepo`：Git 子进程封装、状态/差异解析与提交图谱布局。
- `internal/remote`：Noise IK 端到端加密远程协议、隧道管理、远程桌面客户端与零依赖局域网回退页。
- `web/`：现代响应式 Web 工作台（Vite 6 + React 19 + TypeScript + Tailwind CSS v4 + Framer Motion）。
- `tools/icon`：基于 MyGo 矢量绘制器生成应用深浅色图标与 Windows `.syso` 资源。

布局灵感参考 [ZCode](https://github.com/zai-org/ZCode) 的项目工作区组织；全部界面与代码均为独立实现。
