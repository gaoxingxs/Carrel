# Git 提交、推送与提交信息生成调研

2026-11-25 实现手动提交、推送及单次调用 Agent 生成提交信息；2026-11-26 调整提交框为按需展开，补齐变更分组、批量索引操作与暂存区差异预览。

## 已实现的交互

变更面板的“工作区”范围默认显示文件列表，点击工具栏“提交…”才展开底部提交信息框并聚焦。关闭按钮或输入框内 Esc 收起并保留草稿，成功提交后清空并收起，失败时保留输入并显示原因。Ctrl+Enter（macOS ⌘Enter）提交已暂存内容。草稿按仓库保存在本次应用运行期间，切换仓库后可返回继续编辑。

文件按冲突、已暂存、未暂存和未跟踪分组；部分暂存的同一文件出现在两个分组。已暂存差异只读比较 HEAD 与索引，未暂存差异比较索引与工作文件，新文件比较空内容。每组可折叠，支持目录／列表切换、文件路径过滤、文件与分组暂存／取消暂存，目录右键菜单支持批量操作。过滤后的分组和目录操作只处理匹配文件；“更多”里的全部暂存／取消全部暂存处理整个仓库。冲突单独展示，只能逐文件手动标记解决。文件右键还可打开工作文件、复制相对路径。“更多”提供推送确认窗口与图谱入口。

提交使用真实 Git 索引，部分暂存文件的后续修改保留在工作区。空信息、没有暂存内容或存在未解决冲突时不可提交。Git 的提交钩子、作者身份和签名配置照常生效；失败保留信息和暂存内容。

交互参考：[VS Code 的暂存与提交](https://code.visualstudio.com/docs/sourcecontrol/staging-commits)、[IntelliJ IDEA 的提交与暂存区](https://www.jetbrains.com/help/idea/commit-and-push-changes.html)。本次补齐文件分组与索引差异预览，尚未实现块／行暂存、shelf、amend 或三方冲突合并编辑器。

分组和目录行按状态、过滤条件与折叠版本缓存，列表虚拟化复用现有控件，不增加 Git 查询或闲置轮询。批量索引操作通过一次 Git 子进程接收 NUL 分隔的字面路径，避免特殊文件名匹配其他文件、命令行长度上限和逐文件启动进程的开销。

“此会话”仍是与会话起始快照的比较，可能包含已经提交的修改，因此该范围不显示提交入口。

图谱工具栏增加向上箭头和领先提交数。打开后显示实际检出分支、远程仓库、目标分支和“设为上游分支”。已有上游时预填该目标；否则优先 origin，再取第一个已配置远程，并默认建立上游。图谱的分支筛选不改变推送来源。

点击确认才执行推送。后端先复核分支和 HEAD，然后用明确的单分支 refspec 推送；不会强推、连带推送标签或子模块。没有提交、游离 HEAD、缺少远程、无效目标分支和非快进都会显示错误。Git 凭据助手可按原有配置进行认证。

索引变更、提交、推送和已有抓取／拉取操作互斥。文件系统、子进程工作在后台执行，结果回到 UI 主线程。提交和网络操作上限为 2 分钟；远程信息只在打开推送窗口时查询，不增加闲置轮询。当前实现不提供强推、amend、自动暂存提交或自动推送。

## Agent 能否生成提交信息

可以通过 CLI 的单次非交互模式实现，不需要 ACP，也不必把生成任务放进正在运行的对话。

| Agent | 已确认入口 | 输出与会话控制 | 证据 |
| --- | --- | --- | --- |
| Codex | `codex exec`；`-` 从 stdin 读提示 | 最终文本输出到 stdout；`-o` 写最终结果；`--ephemeral` 不保留会话；`--sandbox read-only` | [官方文档](https://developers.openai.com/codex/non-interactive-mode)、[参数源码](https://github.com/openai/codex/blob/main/codex-rs/exec/src/cli.rs)，本机 0.169.0 帮助确认 |
| Claude Code | `claude -p` | text/json；`--tools ""` 关闭内置工具；`--strict-mcp-config` 限制 MCP；`--no-session-persistence` | [官方 CLI 参考](https://code.claude.com/docs/en/cli-reference)，本机 2.1.331 帮助确认 |
| Pi | `pi -p`，支持管道 stdin | `--no-session`；本机 `--no-tools`、`--no-extensions`、`--no-mcp` 可关闭工具及扩展入口 | [官方 npm 包文档](https://www.npmjs.com/package/@mariozechner/pi-coding-agent)，本机 1.5.2 帮助确认 |
| CodeBuddy Code | 本机命令 `cbc -p`，官方名为 `codebuddy -p` | text/json/stream-json；`--tools ""`、`--strict-mcp-config`、`--no-session-persistence` | [官方 CLI 参考](https://www.tencentcloud.com/document/product/1316/84467)，本机 2.186.0 帮助确认 |
| Antigravity CLI | `agy --print` / `-p` | text/json/stream-json；`--print-timeout` 设置超时；存在 sandbox、会话临时 settings 参数 | 仅本机 `agy --help` 确认；无会话持久化和完全禁用工具的方式尚未确认 |
| OpenCode | `opencode run` | 可在脚本中提交提示而不打开交互界面 | [官方 CLI 文档](https://opencode.ai/docs/cli/)；本机未安装，具体输出协议和权限约束待适配验证 |

这些结论来自文档和 `--help` / `--version` 检查。本次未发起模型请求，未验证账户额度、网络连通、生成质量或真实耗时。

## 单次生成提交信息

提交信息框按需展开在变更面板底部，文件列表在上方滚动。暂存改动后，点击提交框右上角的 Agent 图标生成信息；图标右侧的下拉箭头用于选择 Agent，选择本身不会触发生成。生成期间原图标位置显示进度，点击可取消。独立调用所选 CLI，结果填入可编辑草稿，之后由用户点击提交。选择保存在数据目录的 `workspace.json` 中（`commitMessageAgent`），跨项目和应用重启生效，与会话的 Agent 选择互不影响。首次默认优先使用已安装的上次会话 Agent，否则选择首个已检测到的受支持 Agent；保存过的选择不会因暂时找不到命令而被静默替换。

- `git write-tree` 捕获暂存树，使用不可变的 HEAD 与树对象生成差异，未暂存及未跟踪内容不会进入提示词。支持首次提交。补丁最多 48 KiB、统计最多 8 KiB、最近 5 条提交标题最多 2 KiB；超出时明确告知模型有省略，二进制内容只使用 Git 的摘要。禁用 external diff 和 textconv。
- 复用本机登录和模型配置，以及设置中启动命令的可执行文件。仅保留模型参数（Codex 另保留 profile；Pi 另保留 provider/thinking），忽略交互会话、resume、工具授权和任意配置覆盖。支持标准 npm 安装的 Windows 启动入口以及直接配置 `node 脚本路径`；不能识别的脚本会提示改为实际可执行文件。
- 在独立临时目录中运行，提示词通过 stdin 传入，不拼接 shell 命令，不启动终端或会话。Windows 直接调用 npm 对应的 exe 或 Node 入口，保留空参数和中文输入。开始前检查所需 CLI 参数；版本太旧时显示升级提示。
- Codex 使用 ephemeral、read-only，禁用 shell、hooks、apps、multi-agent 和网页搜索，并读取 MCP 配置逐个禁用服务器。空 `mcp_servers={}` 不能清除已有配置；实际使用包含服务器名称的 TOML inline table 覆盖 enabled/required，避免带引号的 dotted key 被解析成另一个名称。Claude 使用 safe-mode、空 tools 和 strict MCP；Pi 禁用 tools、extensions、MCP、skills、context files；CodeBuddy 使用空 tools、strict MCP、dontAsk、user settings 和 disableAllHooks。CLI 的全局认证和托管策略仍由各自产品控制。
- 结束后复核分支、HEAD 和暂存树；内容变化时要求重新生成。期间编辑过草稿（包括修改后还原）也不会被生成结果覆盖。切换仓库后结果仅属于原仓库草稿。取消会让迟到结果失效。
- 全程上限 2 分钟，最终信息最多 16 KiB。Windows 使用单次调用专属 Job Object，在进程执行前加入，取消/关闭时结束本次子进程树；Unix 使用进程组。结果和临时目录在调用结束后清理。只有点击生成才探测和调用 CLI，无常驻生成进程，无额外后台轮询。

当前提供 Codex、Claude Code、Pi、CodeBuddy Code。Antigravity 和 OpenCode 的非交互入口已确认，但会话及工具约束尚未补齐，因此不列入生成选择器。

## 验证范围

临时仓库测试覆盖首次提交、含中文和换行的提交信息、部分暂存、未跟踪文件保留、空信息、没有暂存、未解决冲突、提交钩子失败、首次发布与上游设置、推送到异名分支、只更新单分支、分支与 HEAD 变更、游离 HEAD、无效分支名、远程非快进拒绝。推送全部使用本机临时裸仓库。

`ui.NewTester` 覆盖输入、暂存、提交、草稿保留、仓库切换、图谱筛选与实际推送分支的区分，以及 300 像素宽、最大字号下的亮／暗界面。网络认证和真实远程推送不在本次自动验证范围内。

Git 后端与国际化包全量测试、相关桌面 UI 测试、原有抓取／拉取测试及 `go vet ./...` 通过。Windows 测试版通过原生窗口显示、ConPTY 回显、最小化期间更新与进程退出自检；测试使用独立数据目录和无个人配置的 PowerShell，结束后关闭窗口。二进制位于 `artifacts/git-actions-build/Carrel.exe`，当前安装版未替换。

生成测试使用伪 CLI：覆盖四种适配器、原样传递中文与特殊字符、空 tools 参数、错误结果、输出限长、取消派生进程、隔离目录清理，以及实际 UI 的选择持久化、生成后编辑、期间修改草稿/索引/HEAD、取消、超时及跨项目草稿隔离。本机 CLI 仅做帮助参数及 MCP 配置的只读兼容检查，不发起模型请求，因此未验证真实账户连通、生成质量和耗时。截图和新测试版分别输出到 `artifacts/commit-generation`、`artifacts/commit-generation-build`。
