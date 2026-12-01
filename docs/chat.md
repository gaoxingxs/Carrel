# CLI Chat 视图

Carrel 的桌面 Chat 使用 MyGo v0.10.0 Native UI。Agent 仍由原有 CLI 命令启动，使用同一个 PTY、本机配置和会话；不使用 ACP、SDK、app-server 或 WebView。

支持 herdr-core 管理的终端。Chat 与 Terminal 共用 `terminal.Terminal`；herdr-core 模式下输入经 `coreConn → hc.Stream` 发回原 CLI，屏幕输出由同一连接提供。消息正文仍增量读取 CLI 会话文件。核心连接丢失时禁止发送，恢复连接后重新核对进程和当前问题。

## 阅读与定位

Agent 自带的子智能体可从 Chat 顶部入口和委派调用下的卡片查看，使用独立的只读原生消息列表。兼容范围、记录格式与资源策略见 [原生子智能体](native-subagents.md)。

- Claude Code、Codex、Pi、CodeBuddy Code、Antigravity CLI、OpenCode 的持久化记录支持 Chat / Terminal 切换；切换不会启动第二个 Agent。尚未绑定记录时显示原终端。
- 右侧短横线导航可悬停查看提问并点击跳转。Chat 右上角搜索按钮、Ctrl+F / Ctrl+Shift+F（macOS ⌘F）打开内联全文搜索，无搜索弹窗。Enter / Shift+Enter 定位下一处 / 上一处，Esc 关闭；命中工具输出时自动展开。左侧搜索和快捷搜索支持跨会话全文查找，详见 [全文搜索与性能](search.md)。
- 上翻阅读时，追加消息不会抢滚动位置；“Jump to latest”恢复跟随。分屏分别保存阅读位置和草稿。
- 打开长会话时先在后台完成历史索引，消息列表第一帧直接显示末尾；历史分批加载和首次正文补全不播放跟随动画。切回已打开的会话保留阅读位置，补齐离开期间的记录时不滚屏；正常新回复继续平滑跟随。
- 模型请求失败以红色错误消息显示：读取 Codex 的 `event_msg/error`、Claude 的 API 错误回复、Pi 的 `stopReason:error/errorMessage` 和 CodeBuddy 的 `providerData.error`（含 `skipRun`）。Pi 的部分回复保留，错误另列；用户主动中止与元数据不会被当成 API 失败。
- 仅显示在终端的错误（例如 Codex 的 `Selected model is at capacity`）通过现有可见终端探测显示在输入框上方，可直接打开 Terminal。解析限制为末尾 100 行／32 KiB，提示最多保留 4 KiB；不增加定时器和终端读取。新输入、屏幕恢复、后续回复、断连或进程变更后清理过期提示。普通正文及工具的编译错误不按关键词泛化为 CLI 失败；OpenCode、Antigravity CLI 尚未适配终端错误识别，可在 Terminal 查看此类错误。
- 支持 Markdown 与代码复制。参考 [Orca](https://github.com/stablyai/orca) 的 Chat UI：连续的工具调用合成一行（“读取了 2 个文件，运行了 1 条命令”），失败数单独标出，展开后每次调用一行（动作 + 文件/命令/模式），再展开看输入、diff 和输出；读写文件的调用可直接打开文件。目标在增量索引时从工具输入中取出，不额外读取正文。用户消息为右侧气泡，过长时折叠；时间与复制在悬停时出现，不占行高；Agent 工作中时末行显示已用时间。超过 12,000 字节的正文可在原生弹窗查看全文：Markdown 内容和读取 `.md` / `.markdown` / `.mdx` 文件的输出默认渲染，支持切换源码；普通文本、JSON、已知代码文件、错误和原始工具输入默认按原文显示。全文复制始终保留原始文本；Markdown 文件预览去除读取工具添加的连续行号前缀，相对链接与图片按文件所在目录解析。对话、工具输出和搜索结果共用这一行为。
- Enter 发送，Shift+Enter 换行；中文输入法组词时不发送。普通消息最多 64 KiB。
- Esc 通过同一个终端连接发送给 CLI，中止当前任务或退出 CLI 菜单；补全、搜索和应用弹窗优先处理 Esc。取消时停止尚未发出的 Enter 和排队消息，草稿保留。发送前在后台核对进程，退出、断连或切换终端后不向旧目标输入。
- 输入框首行按 ↑ 回看之前发送的内容，末行按 ↓ 前进，回到末尾恢复未发送草稿及附件。支持已有记录、尚未写入记录的发送内容和当前窗口发送过的命令；补全菜单、选区、带修饰键的方向键及中文组词保留原行为。历史正文复用后台按需读取，最多浏览最近 100 条记录，另保留最多 100 条／1 MiB 的本地提交；分屏独立。
- 输入区显示会话记录中的模型、思考等级和当前上下文占用，下方显示该对话的项目与分支。Codex 使用 `last_token_usage` 和 `model_context_window`；Claude/Pi 显示最近请求包含缓存与输出的 token 数。源未提供总容量时不推算百分比，未提供思考等级时显示 `—`。子代理（sidechain）、meta 记录和 Claude 的 `<synthetic>` 错误占位不计入。元数据在增量索引解析消息的同一次 JSON 解码中读取，不另加文件轮询或二次解码。
- 支持粘贴剪贴板图片、文件以及添加附件。图片保存为本地 PNG，附件在草稿内可移除，切换 Chat/Terminal 后保留；发送时以 `Attached file: <path>` 提交给原 CLI 读取，不上传到另一服务，也不通过私有协议注入模型图片。保存文件在后台完成，发送前等待保存结束。
- 发送先粘贴，屏幕出现对应回显（或 Codex 的 `[Pasted Content N chars]` 占位）并持续 300 ms 后再发送独立 Enter，避开 [Codex 的 120 ms 粘贴保护窗口](https://github.com/openai/codex/blob/main/codex-rs/tui/src/bottom_pane/paste_burst.rs)。屏幕出现菜单时不输入；选项全部来自本条消息的编号列表不算菜单。
- Enter 之前被中断（外部输入、切到 Terminal、隐藏 Chat、进程变更）时不按 Enter；已粘贴的文字留在 CLI 输入框，重试只补 Enter，不重复粘贴。其他输入介入后不再认领该文字。
- Enter 之后只有 CLI 自己的记录才算发送成功：发送后新追加的用户消息，或 Claude Code 排队时写下的 `queue-operation`/`enqueue`。确认由发送任务自己增量读取，隐藏 Chat 不影响。会话记录尚未生成时等待 CLI 创建；尚未绑定会话记录时无从确认，Enter 送达即视为已发送。Agent 空闲时 8 秒、工作中 10 分钟仍未确认，或进程变更时保留草稿并锁定 Chat，提示到终端核对，不自动重发；切到 Terminal 即解除锁定。
- 发送或保存粘贴图片期间若会话记录路径变化（首条消息生成文件、`/clear`），草稿、附件和发送状态转入新视图。

## 命令、模型与分支

- 输入 `/` 可选择命令，Enter 补全并执行，Tab 或点击建议只补全；含参数的命令可补全后继续编辑。`@` 文件和 `$` 技能仍只补全。命令送入原 CLI，等待它打开交互期间暂停发送后续消息。
- 输入区的模型和思考等级可点击，分别打开 CLI 的 `/model`；Pi 的思考入口打开 `/thinking`。草稿和附件保留，不会作为设置命令的参数发送。
- Codex 的编号模型／思考菜单、Claude Code 的编号模型菜单和左右调整 effort、Pi 的模型与 Thinking Level 菜单可在 Chat 内操作。只显示 CLI 实际提供的选项；上一项／下一项用于滚动 CLI 的长列表。选择前检查进程及界面，先确认光标落在目标选项再提交。Claude 菜单明确提供 `s` 时只应用于本次会话。模型和思考等级标签仍以 CLI 会话记录报告的状态为准，某些 CLI 要到下一轮对话才更新标签。
- 未识别的菜单保留原终端交互；仅打印到终端的命令输出会打开 Terminal，避免命令结果消失。Agent 正在工作的命令保持 Chat。
- 输入区下方分支可点击，按会话工作目录后台读取仓库的本地分支，支持筛选和切换。不会跟随右侧检查器切到别的仓库；同目录 Agent 工作或 Git 写操作进行中时禁止切换。Git 自行拒绝会覆盖本地修改或已被另一 worktree 占用的分支；不强制切换、不自动 stash，不运行 checkout hook。远程分支和新建 worktree 继续使用工作区相关入口。
- 模型菜单复用已有可见终端探测，没有额外常驻轮询；分支列表仅打开时读取，所有 Git 操作在后台执行。

`TestChatNativePTYModelPicker` 在 Windows ConPTY 中运行本地模拟 CLI，验证输入 `/model`、选择模型、选择思考等级、实际结果写盘和进程退出后的输入保护。未调用真实模型。`ui.NewTester` 覆盖补全、草稿保留、菜单布局与会话仓库的分支切换；Git 测试覆盖冲突拒绝、过期分支和 worktree 占用。

键盘回归按六种 Chat 智能体各自的记录格式验证 Esc 与输入历史，覆盖分屏隔离、中文组词、补全／搜索优先、长消息完整读取、附件及草稿恢复、取消延迟 Enter 和过期进程保护。`TestChatNativePTYModelPicker` 与 `TestChatHerdrCoreKeyboard` 还用本地模拟 CLI 验证任务中止后进程继续存活、Esc 退出菜单、↑ 重用命令及最终进程退出；后者需设置 `CARREL_TEST_HC=1` 和 `MYGO_GHOSTTY_VT`。OpenCode、Antigravity CLI 已加入历史、Esc 和模拟 CLI 发送回归；其专属菜单和问卷布局未完成逐版本验证。

## 在 Chat 回答

可识别的 CLI 问卷显示在输入框上方，阅读历史消息不会把问卷滚走。普通对话草稿和每题回答分别保存。

| 交互 | Chat 行为 |
| --- | --- |
| 单选与审批 | 简单菜单点击选项即确认；带说明或自定义回答的问卷选择后提交。不自动批准 |
| 多选 | 勾选多个答案后提交；逐项确认 CLI 勾选状态，再按 Enter |
| Other / Type something | 输入自定义文字；等待 CLI 进入编辑状态后粘贴，再确认回显。多选可同时提交普通选项与自定义回答 |
| 补充说明 | Codex 问卷提供 Add notes；选项和说明一起提交 |
| 连续问题 | 自动显示 CLI 的下一题；有已知导航按键时提供上一题、下一题。最近 32 题草稿保留 |
| 自由文本 | 输入中文、多行文字；已识别的 Codex/Pi 编辑器支持替换已有内容，并确认清空及回显 |
| 多字段表单 | 为每个字段显示输入框，逐个切换焦点、更新并核对值，最后提交 |
| 汇总确认 | 显示 CLI 汇总；点击 Submit all answers 才发送最终确认 |

每次输入前重新核对 Agent 进程、问题身份、当前状态和其他输入。分步操作等待连续两次相同的 CLI 状态，避免把重绘过程当成新问题。单步等待上限为 4 秒；超时、问题变更、进程退出、切换终端或其他输入介入时，停止后续按键并保留草稿。手机端输入也参与冲突检查。点击提交期间禁止重复提交。

## 适配范围

已按官方源码、快照或公开示例核对以下布局，并使用回归测试覆盖：

- Codex `request_user_input`：Question n/m、编号选项、换行描述、None of the above、Tab 补充说明、自由输入及题目切换。
- Pi 官方 `question.ts` / `questionnaire.ts` 示例：Type something、Your answer 编辑器、逐题回答、标签导航及 Ready to submit。
- 明确标注 Space toggle 的方框多选、圆点单选，以及带 `[multi-select]` 的自定义输入阶段；覆盖 Pi 扩展使用的这些形态。
- 明确标注 Tab 切换字段和 Ctrl+U 清空的 `Label: [value]` 表单。
- 带可见指针和 Enter 提示的通用编号菜单，包括简单审批。

上述交互遵循 CLI 默认按键。测试覆盖已识别的布局，不等于已逐版本实测四种 Agent 的全部 TUI：Claude Code / CodeBuddy 的复杂问卷、第三方 Pi 扩展的其他布局和自定义键位，仍需实际使用时核对。分页导致选项不完整、隐藏字段、巨型粘贴只显示占位符等情况不会猜测提交。登录、附件及无法完整识别的布局保留 Terminal 入口。Chat 与 Terminal 操作的是同一进程。

## 性能与资源

`CLI JSONL / SQLite → 后台索引 → 可见正文按需读取 → 原生虚拟列表`。索引保存 ID、角色、时间、工具关联、文件偏移及最多约 320 字节的摘要，正文保留在原文件。

- 可见 Chat 每 250 ms 检查文件；文件不变时不重读正文。隐藏视图停止轮询并释放正文缓存。
- JSONL 每批最多 512 条记录，SQLite 最多 128 条，约 2 MiB；单条记录最多 16 MiB。每批等待 UI 消费后继续，避免后台积压。
- 正文缓存最多 80 项、约 8 MiB；单个大条目允许超过预算，但仍受记录大小限制。
- 问题探测仅在可见 Chat 的相关活动之后或等待回答时进行，每秒最多两次，同时最多一个读取。解析限于末尾 100 行 / 32 KiB。
- 分步输入期间暂时以 60 ms 间隔观察回显；完成或中断后恢复普通探测频率。终端读取、解析及进程检查都在后台，UI 状态只在主线程修改。
- MyGo `Text()` 会复制终端文本及滚动历史，因此终端历史上限仍影响读取开销；限制解析尾部并不能消除这部分复制。

## 验证

`TestChatHistoryOpensAtEndWithoutScrolling` 用 2,048 条消息和末尾元数据验证分批索引：历史未读完时不构建消息行、不请求正文，列表首次显示和正文补全时均停在末尾；后续新回复恢复平滑跟随。`TestChatReactivationPreservesPositionWithoutAnimatingBacklog` 覆盖停在底部和上翻阅读两种状态下的隐藏、返回及后台新增消息。

Windows / Intel Core i7-1165G7 / MyGo v0.9.2。`ui.NewTester` 覆盖消息锚点、万条消息虚拟列表、保留滚动位置、工具结果、日志追写和替换、分屏，以及问卷的过期拒绝、重复点击、草稿保留、超时和外部输入中断。

`TestChatNativePTYQuestionnaire` 通过真正的 Windows ConPTY 运行本地模拟 CLI。它独立处理按键并重绘问卷，最后把接收结果写成 JSON：测试核对多选、自定义中文多行、返回修改、补充说明、字段替换、已有自由文本替换和最终确认；CLI 退出后检查发送被禁止。没有向真实模型提交任务。

`TestChatHerdrCoreQuestionnaire` 复用上述完整问卷，通过已安装的 herdr-core 执行，并检查断连时拒绝发送。测试使用独立临时数据目录、Carrel 的 `carrel` core session，以及带 `carrel.spike=1` 的测试终端；结束时销毁并移除该终端。运行方式：设置 `CARREL_TEST_HC=1` 与 `MYGO_GHOSTTY_VT`，执行 `go test ./internal/desktop -run '^TestChatHerdrCoreQuestionnaire$' -count=1 -v`。

`scripts/verify.ps1` 编译原生程序，运行全套测试和 `go vet`，再打开独立数据目录的原生窗口自检，验证 PTY、消息定位、目录和同一终端切换，并关闭测试窗口。它只对已安装 Agent 执行 `--version`。

本轮基准（与全套检查同时运行）：万条消息约 1.06 ms/frame、4,880 B/frame；空闲索引约 0.28 ms/op、488 B/op；问题解析约 0.14 ms/op、5,948 B/op。此前空闲环境测得万条消息约 0.61 ms/frame。基准是 CPU 测试帧，不代表 GPU FPS 或端到端响应时间，也不包括 MyGo 复制终端文本的成本。本轮原生窗口自检峰值工作集约 146 MiB，报告时 Go 堆约 18 MiB；包含整个应用的文件树、Git、终端及窗口资源，不是 Chat 的净增量。

Chat 的更新取决于 CLI 写盘，不能保证逐 token 显示；记录按持久化顺序展示，目前没有重建 Pi 分支、Claude rewind 等活动分支视图。全文搜索覆盖当前支持的六种 Agent 的可读取文本记录，范围与显示边界见 [全文搜索](search.md)。

## 参考

- [Codex 问卷状态机与快照](https://github.com/openai/codex/tree/main/codex-rs/tui/src/bottom_pane/request_user_input)：选项、说明、切题及提交行为。
- [Pi 官方扩展示例](https://github.com/earendil-works/pi/tree/main/packages/coding-agent/examples/extensions)：question 和 questionnaire 的输入阶段。
- [Pi ask-user-question 扩展](https://github.com/emanuelcasco/pi-mono-extensions/tree/main/extensions/ask-user-question)：方框多选、Other 编辑器及汇总结构；未安装此扩展。
- [claude-pty-wrapper](https://github.com/kcosr/claude-pty-wrapper) 与 [claude-code-viewer](https://github.com/d-kimuson/claude-code-viewer)：PTY + JSONL 和会话阅读的参考。Carrel 使用自己的终端生命周期和记录解析，没有引入这些项目的运行时。
