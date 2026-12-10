# Carrel

一个使用 **Go + MyGo v0.11.1 Native UI** 开发的 Agent CLI 桌面工作台。窗口、文件树、Git 面板、弹窗和终端均由原生 UI 绘制，没有 WebView 或 JavaScript 前端。

![原生工作台](docs/images/native-workspace.png)

## 使用

从 [GitHub Releases](https://github.com/gaoxingxs/Carrel/releases/latest) 选择对应系统与架构的附件，已有版本以附件实际内容为准。发布工作流提供 Windows amd64 安装包及便携 ZIP、Linux amd64 / arm64 的 tar.gz / DEB / RPM，以及 macOS Intel / Apple Silicon 的 DMG。

设置 → 关于可查看当前版本、手动检查最新正式版，并访问 GitHub、发行记录和问题反馈。发现新版后，“下载新版”打开对应发行页；检查在后台执行，使用系统或环境变量配置的代理，空闲时不轮询。

Windows 安装包按用户安装，便携包完整解压后打开 `Carrel.exe`；Linux tar.gz 完整解压后运行 `carrel`，系统需安装 GTK 3；两者都需保留同目录终端库和资源。macOS 13.0+ 从 DMG 将 `Carrel.app` 拖入 Applications，当前构建使用 ad-hoc 签名，尚未配置 Apple 公证。包格式与验证说明见 [发布流程](docs/releases.md)，版本变更见 [更新记录](CHANGELOG.md)。

1. 首次打开按引导添加项目（主目录，可加多个附加目录），并可一键安装 herdr-core。
2. 新建终端（Ctrl+Shift+T），直接运行 `claude`、`codex` 等；或用“启动 Agent”选择 Claude Code、Codex、Antigravity CLI、CodeBuddy Code、Pi、OpenCode 或自定义程序。
3. 右侧可浏览文件、查看差异和提交图谱；“此会话”只显示 Agent 启动后的改动。命令面板（Ctrl+Shift+P）可以找到所有命令、会话和项目。

各 Agent 使用本机安装的 CLI 与其已有配置。程序不会安装 Agent 或代填登录信息；在待办中确认“创建工作树并执行”时，会将任务内容交给所选 Agent。未安装的 CLI 会显示清晰错误。附加目录会传给 Claude/Codex 的 `--add-dir` 和 Gemini 的 `--include-directories`；所有进程也会收到 `CARREL_PROJECT_ROOT` 与 `CARREL_EXTRA_DIRS` 环境变量。OpenCode 和自定义程序如需更多目录权限，按其 CLI 的配置或启动参数设置。

在终端里直接运行 `claude`、`codex` 等 CLI 也会被识别，并加入项目的会话列表。

Claude Code、Codex、Pi、CodeBuddy Code、Antigravity CLI 和 OpenCode 的会话支持原生 **Chat / Terminal** 双视图。CLI 继续在原终端运行，Chat 读取其持久化记录；切换视图不启动第二个 Agent，不使用 ACP。右侧提问导航可定位用户消息；Ctrl+F / Ctrl+Shift+F（macOS ⌘F）打开右上角内联全文搜索，支持提问、AI 回复和工具输入输出，高亮命中内容。左侧搜索与快捷搜索也可查找完整对话并直达命中位置，详见 [全文搜索](docs/search.md)。上翻阅读时追加消息不会抢滚动位置，“回到最新”恢复跟随；源记录改写或删除时重新建立视图。工具输出默认折叠，长消息可打开全文。可识别的问卷在 Chat 中支持单选、多选、自定义回答、补充说明、连续问题、字段填写和最终确认；每一步核对 CLI 状态，返回问题时保留草稿。详情见 [Chat 视图](docs/chat.md)，各 Agent 的命令、模型菜单、子会话等差异见 [能力表](docs/agent-adapters.md)。

项目列表上方的 **Tasks / 待办** 提供四象限任务面板：先记录，再选择项目和 Agent 开始执行；每个任务创建独立工作树，自动传入任务内容。支持拖动调整象限、搜索、完成和恢复。Windows/Linux 快捷键 Ctrl+Shift+D，macOS ⌘D。详见 [交互调研与性能验证](docs/tasks.md)。

侧栏 **Usage / 用量** 读取六个默认智能体的本地日志，按时间、项目、智能体和模型统计 Token、缓存命中率与费用估算，展示每日趋势和会话明细。首次打开后台建立索引，之后增量读取；支持本地模型单价，未知费用显示为空。详见 [调研、统计口径与性能实测](docs/usage.md)。

右上角文件管理器按钮左侧的 **每日用量** 使用独立仪表盘图标，点击后在按钮下方带动画展开原生面板。首版支持 Antigravity 桌面端与 CLI：默认显示费用／调用／Token／缓存命中四项指标、7 天／30 天／全部账本与模型费用趋势；可按天、模型、会话下钻调用明细，筛选缓存未命中，并查看每小时／每日生成速度。费用依据注明日期的离线参考价估算，本地自定义价格优先。Windows 已验证版本可只读采样运行中 CLI 的 5 小时／每周额度缓存、重置时间与观测变化，不向 Google 或本地额度 RPC 发请求。macOS／Linux 支持本地账本，额度采样暂不可用；其他智能体保留扩展接口。详见 [平台边界与统计口径](docs/antigravity-usage.md)。

有 worktree 的项目按“项目 → 主目录 / 工作树 → 会话”显示，点击分支行直接切换，箭头只展开收起。没有 worktree 的项目保持普通列表。项目行的分支图标（Ctrl+Shift+N）打开创建与管理窗口。文件、Git、新终端和外部编辑器跟随所选目录；已有终端继续在原目录运行，切回会恢复本次打开窗口期间上次查看的标签和分屏。支持新建分支、已有分支及发现外部 worktree。移除仅适用于 Carrel 创建的干净目录，需要确认并保留分支和历史；终端未停止、文件未保存、有未跟踪或被忽略文件时会阻止移除。详见 [交互调研、资源开销和验证](docs/worktrees.md)。

变更面板按冲突、已暂存、未暂存和未跟踪分组，支持目录／列表切换、路径过滤、批量暂存与取消暂存，并分别预览暂存区和工作区差异。提交信息框默认收起，点击“提交…”后展开；关闭时保留草稿，成功提交后清空并收起。也可选择 Codex、Claude Code、Pi 或 CodeBuddy Code 单次生成提交信息，结果可继续编辑。Git 图谱工具栏可推送当前分支，确认远程仓库与目标分支，并可建立上游跟踪；非快进会被拒绝。详情见 [Git 操作](docs/git-actions.md)。

本机安装了 [herdr-core](https://github.com/herdrdev/herdr-core)（`hc` 在 PATH 中）时，终端运行在 herdr-core 里：关闭窗口只是分离，程序继续运行，再次打开会恢复标签页和画面；关闭标签页或停止会话才会结束程序。未安装时使用本机 ConPTY，关闭窗口即结束终端。设置中显示当前的终端后端。

启动参数每行一个参数，含空格的路径作为整行填写，不加外层引号。可以输入 CLI 的 `resume` 子命令及会话 ID，打开已有的 Agent 对话。

会话按最近活动排序。右键会话可重命名、停止、重新启动；右键项目可编辑目录或移除项目。使用 herdr-core 时，右键运行中的会话可以“启动子 Agent”，Agent 通过 `hc run --bg` 创建的子终端也会自动显示为可折叠会话树；支持独立查看 Chat / Terminal、继续交互和窗口重开后的恢复。详见 [子 Agent 的调研、实现与验证](docs/subagents.md)。终端支持中文输入、ANSI 彩色、滚动历史、鼠标、复制粘贴与原生右键菜单。

退出时会保存终端快照。重启应用可查看历史；**重新启动**会启动原先的命令，恢复 Agent 的模型上下文需要该 CLI 的 `resume` 功能。工作台不会把一段终端历史冒充为仍在运行的 Agent 会话。

应用快捷键在 Windows 和 Linux 上是 Ctrl+Shift，在 macOS 上是 ⌘；Terminal 里的单独 Ctrl 键留给终端程序（如 Ctrl+R 搜索历史）。Chat 下另外支持 Ctrl+F 搜索当前对话、Ctrl+K 打开快捷搜索。

| Windows / Linux | macOS | 功能 |
| --- | --- | --- |
| Ctrl+Shift+P | ⌘K | 命令面板：命令、会话、标签和项目 |
| Ctrl+Shift+T | ⌘T | 新建终端 |
| Ctrl+Shift+N | ⌘N | 工作树 |
| Ctrl+Shift+O | ⌘O | 添加项目 |
| Ctrl+Shift+W | ⌘W | 关闭终端 |
| Ctrl+Tab / Ctrl+Shift+Tab | 同左 | 切换标签 |
| Ctrl+Alt+1…9 | ⌘1…9 | 第 N 个标签 |
| Ctrl+Shift+J | ⌘J | 下一个需要你的 Agent |
| Ctrl+Shift+\ | ⌘\ | 分屏 |
| Ctrl+Shift+B | ⌘B | 专注模式 |
| Ctrl+Shift+R | ⌘R | 刷新文件与 Git |
| Ctrl+, | ⌘, | 设置 |
| Ctrl+Shift+C / Ctrl+Shift+V | ⌘C / ⌘V | 终端复制 / 粘贴 |
| Ctrl+鼠标滚轮 | ⌘+触控板缩放 | 缩放终端文字 |

Markdown 文件默认按渲染效果显示，标题栏右侧可切换预览与源码。标题栏的“打开方式”可在 VS Code、Cursor、Windsurf、Winc、文件管理器和终端中打开项目；设置里可以排序、开关、为每个应用换图标（图片、.ico、程序或快捷方式），也可以添加自己的应用（程序、参数，是否只传主目录）。变更面板支持暂存、取消暂存和差异预览；图谱显示所有本地引用的最近 160 个提交，包含真实的分支和合并关系。多个目录可以独立选择 Git 仓库。空仓库和非 Git 目录均可正常作为工作区使用。

文件弹窗右上角的“使用默认应用打开”按钮可将 HTML、文本和图片等文件交给系统关联的应用。打开的是磁盘上已保存的文件，弹窗里的未保存编辑会保留；历史提交快照不提供此按钮，已删除文件不可打开。

## 开发与构建

需要 Go 1.27.3+，Git 用于版本控制面板。Windows 需要支持 ConPTY 的 Windows 10/11；当前已在 Windows amd64 上完成原生窗口与终端验证。

```powershell
$env:GOFLAGS = '-tags=mygo_nowebview'
go tool mygo dev
go tool mygo build -skip-installer
```

MyGo CLI 会下载并校验终端 DLL，然后把它放入产物目录。普通 `go build` 不会自动准备这个动态库。无需 npm、Node、CGO 或 WebView2。

Windows 可执行文件的图标、清单与版本资源来自仓库根目录的 `carrel_windows_*.syso`（MyGo 见到应用自带的 .syso 就不再生成自己的）：16–48 像素的图标按各自尺寸对齐像素单独绘制，不由大图缩小。修改 `mygo.json` 的名称、版本或标识，或修改图标后，运行 `go run ./tools/icon -syso` 重新生成；`go test ./tools/icon` 会发现过期的资源。

Windows 构建使用 `mygo_nowebview` 去除 WebView2 代码。CI 和验收脚本已设置该标签；macOS 下此标签不改变后端。手机页面仍在手机浏览器中运行。

```powershell
# 指定项目与独立数据目录
.\dist\windows-amd64\Carrel.exe --project D:\code\my-project --data D:\carrel-data

# 普通测试和静态检查
go test ./...
go vet ./...

# 包含真实终端绘制、生命周期以及本机已安装 CLI 的 --version 检查
$env:MYGO_GHOSTTY_VT = (Resolve-Path .\dist\windows-amd64\ghostty-vt.dll).Path
$env:CARREL_TEST_CLI = '1'
go test ./... -count=1

# 连接本机 herdr-core 的终端、分离与恢复；测试终端带 carrel 标签，结束后清除
$env:CARREL_TEST_HC = '1'
go test ./internal/hc ./internal/desktop -count=1

# 1000 会话的原生 UI 重绘基准
go test ./internal/desktop -run '^$' -bench BenchmarkNativeWorkspace1000Sessions -benchtime=1s
```

`go tool mygo build`（不加 `-skip-installer`）还会生成按用户安装、无需管理员权限的安装包 `dist/windows-amd64/carrel-setup-<版本>-amd64.exe`；`scripts/verify-installer.ps1` 静默安装到临时目录、运行安装后的自检、卸载并确认没有残留。

`scripts/verify.ps1` 执行构建、测试、静态检查和真实窗口自检。自检临时显示应用窗口，执行一条 Shell 回显命令，输出截图与性能采样后自动关闭。不会启动 Agent 任务。

推送版本标签可通过 GitHub Actions 构建 Windows、Linux、macOS 的发布包，统一生成 SHA-256 校验文件并发布到 Releases；也支持手动构建发布草稿。发布正文包含上次已发布版本到本次的变更，中文在前、英文在后。版本准备、双语条目写法和验收要求见 [发布流程](docs/releases.md)。

## 数据与资源开销

手机访问在「设置 → 手机」开启，支持局域网、手动隧道地址，以及由 Carrel 管理的 Cloudflare Tunnel / Microsoft Dev Tunnels。后两者调用本机官方客户端，生成公网配对二维码，切换方式或关闭访问时回收进程；Cloudflare 支持临时地址、浏览器登录的账号隧道和 Token，账号模式可创建隧道并绑定固定域名；Dev Tunnels 支持微软与 GitHub 设备码登录。安装与连接说明见 [手机访问隧道](docs/phone-tunnels.md)。

多台桌面设备配合手机端使用时，可将静态手机端界面（`internal/remote/web`）一键部署到 Cloudflare Pages，作为固定 HTTPS 入口统一管理并切换多台桌面端（即使其中一台桌面端离线或休眠，也可直接切到其他设备；纯局域网 `http://` 仍自动回退到本机内嵌页面）：

```powershell
# Windows PowerShell（需 Node.js 18+，首次运行将引导登录 Cloudflare）
.\scripts\deploy-pages.ps1 -ProjectName carrel-web
```

```bash
# macOS / Linux
./scripts/deploy-pages.sh carrel-web
```

部署完成后，将输出的 `https://<项目名>.pages.dev` 地址填入「设置 → 设备访问 → 托管 Web 入口」即可；桌面端会自动将其加入 `/ws` Origin 白名单并生成对应的多设备配对链接。

默认数据位于 `%APPDATA%/Carrel`（其他平台使用 `os.UserConfigDir()`），包含 `workspace.json`、`history/*.vt`、窗口布局和新建的 `worktrees/<仓库标识>/<工作树ID>`。设置中的 **Data directory / 数据目录** 可以更改存放位置，重启后生效：默认迁移配置和会话记录、已有工作树保留原路径；也可以同时迁移 Carrel 创建的工作树，或使用独立数据空间。原数据保留备份；迁移需要空目标目录。旧版在项目旁创建的工作树仍可访问和管理。详见 [数据目录与迁移](docs/data-directory.md)。

本程序原名 AgentDesk：首次启动会把 `%APPDATA%/AgentDesk` 的数据移到这里，并接管它留在 herdr-core 里的终端；AgentDesk 仍在运行时会提示先关闭它。配置与快照原子写入；文件和 Git 查询、配置和快照写盘在后台执行。使用本机终端时，退出会关闭各伪终端。

Windows/macOS 关机或注销时，未保存的编辑会写入数据目录的 `recovery/<时间-批次>/`，不覆盖原文件。下次启动会提示恢复目录；按 `index.json` 中的原路径核对文本副本，再手动恢复需要的内容。副本保留原换行格式，数据目录迁移会一起复制；普通关闭仍提示确认。强制终止进程或断电无法保证执行备份。

- 会话、文件、差异和图谱列表只绘制可见行。
- 文件树按展开加载，不扫描整个仓库。监听项目根目录、已展开目录和 Git 元数据，450 ms 合并事件；窗口重新获得焦点时也会刷新。
- 折叠目录深处的外部编辑不会被递归监听，必要时用 Ctrl+R 刷新。
- Git 查询可取消，12 秒超时，输出上限 4 MB；文件预览上限 1 MB。
- 每个终端保留约 2 MB 滚动历史，图片缓存上限 8 MB，最多同时运行 16 个会话。非活动历史视图按需释放。

Windows / AMD Ryzen 5 5600H 的本地测量：单个空闲终端时应用工作集约 **63 MB**，1000 个会话的原生 UI 重绘约 **1.05 ms/次**。工作集不包含 Shell/Agent 子进程，基准也不代表所有 GPU、仓库或 CLI 的表现。最终验收数据在 `artifacts/verification/`，可重新运行脚本获取。

## 代码

- `internal/workspace`：项目与会话模型、持久化、受目录范围约束的文件访问。
- `internal/gitrepo`：Git 子进程、状态与 diff 解析、基于父提交的图谱布局。
- `internal/desktop`：原生视图、终端生命周期、后台任务、文件监听和交互测试。
- `tools/icon`：使用 MyGo 原生矢量绘制器生成应用图标，以及 Windows 可执行文件的资源（`-syso`）。

布局参考了 [ZCode](https://github.com/zai-org/ZCode) 的项目工作区组织；界面与代码为本项目独立实现。
