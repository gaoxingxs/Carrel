# Chat 内的原生子智能体

Chat 顶部的“子智能体”入口列出当前 Agent 自带的子任务。能关联到工具调用的任务，也在该调用下显示卡片。点击后使用 MyGo 原生只读窗口查看消息、工具输入和输出；支持切换子任务及继续查看嵌套任务。

Agent 继续由原 CLI 执行。这里读取 provider 的持久化记录，不创建新终端或 workspace 会话，不调用 ACP、SDK 或 app-server。herdr-core 子终端仍由已有会话树管理。

## 兼容范围

| 内置 Agent | 支持方式 |
| --- | --- |
| Claude Code | `Agent` / `Task`、`toolUseResult.agentId`、`agent_progress` 和异步完成通知；按 `subagents/agent-*.jsonl` 读取 sidechain。目录发现覆盖没有工具关联的旧记录 |
| Codex | 普通或带命名空间的 `spawn_agent`、调用结果中的 `agent_id`、`collab_*` 事件和 wait 返回的状态；按子线程 ID 查找 rollout。记录提供 `subagent_history_start_ordinal` 时排除继承历史，支持显式 ordinal |
| CodeBuddy Code | 直接的 Agent 调用和 `callId` / `call_id`；REPL 的 `replPresentation.calls[].subAgent.descriptor` 提供关联与状态；目录发现覆盖缺少上述字段的记录 |
| Pi | `subagent` 扩展的 `details.results`，包括单任务、并行、链式及嵌套结果。子消息可直接从结果记录中的字节范围读取 |
| OpenCode、Antigravity CLI | 保持现有 Terminal 界面；Carrel 尚未为这两种 Agent 提供 Chat 正文适配，因此本功能不为它们新增 Chat |

原有四种 Chat provider 的主消息、发送确认和全文搜索仍排除 sidechain。子会话只能在显式打开的读取器中解析，不会混入主会话。CodeBuddy 的驼峰 `callId` 同时用于正常工具结果配对。

状态来自明确记录；创建调用返回不代表子任务完成。没有状态依据时显示“状态未知”。缺少子记录时保留任务入口，提示尚未保存；已知路径的文件稍后出现时自动读取。状态是最后一次持久化的报告，刷新速度取决于 CLI 写盘。第三方 Pi 扩展如果未保存上述结果结构，只能显示已记录的委派信息和普通工具结果。

旧 Codex rollout 若未提供继承历史边界，显示其实际保存内容，不猜测裁剪边界。选择子会话不启动或恢复 Agent，也不提供直接发送、停止或审批入口。

## 读取和资源

- 子任务元数据随主 Chat 的增量扫描解析。Claude/CodeBuddy 只枚举当前可见会话的子目录，通常每两秒一次；首次补读每批最多 32 个文件头，未完成时按 250 ms 分批继续。
- 只有被打开的子会话启动正文读取器，复用 `ChatIndex`、消息缓存和原生虚拟列表。切换子任务取消旧读取器，关闭窗口或隐藏主 Chat 释放子正文与读取器。列表支持大量子任务；嵌套打开带循环和深度保护。
- Codex 在打开子任务时才按明确 ID 查找 rollout；不会为所有子任务常驻扫描整个 sessions 目录。
- Pi 保留结果在源文件中的位置。打开后为子消息建立字节偏移，显示单条消息时只读相应范围。单条源记录沿用 16 MiB 限制。
- 文件操作和解析在后台，UI 状态只通过主线程更新。子智能体在不同工作目录运行时，文件链接优先按其记录的 cwd 解析。

## 验证方式

```powershell
go test ./internal/agents -run '^TestNativeSubagents' -count=1
go test ./internal/desktop -tags=mygo_nowebview -run '^TestChatNativeSubagent' -count=1
go test ./internal/agents ./internal/desktop -tags=mygo_nowebview -run '^$' -bench 'Benchmark(NativeSubagent|ChatNativeSubagent)' -benchtime=1s
```

测试包含真实记录结构整理的脱敏样本，覆盖异步状态、并行结果隔离、sidechain 读取、目录发现、缺失/延迟文件、重写、Codex 继承边界、Pi 嵌套、只读保护、内置 Agent 的视图选择和窗口关闭后的释放。设置 `CARREL_NATIVE_CLAUDE_SAMPLE` / `CARREL_NATIVE_CBC_SAMPLE` / `CARREL_NATIVE_CODEX_SAMPLE` / `CARREL_NATIVE_PI_SAMPLE` 为主会话文件，可额外只读验证本机记录；测试仅打印数量，不复制正文。

Windows 原生自检：构建后设置 `CARREL_SMOKE_CHAT=1` 和 `CARREL_SMOKE_NATIVE_AGENTS=1`，以独立 `--data` 目录运行 `Carrel.exe --project <项目目录> --smoke <报告目录>`。报告中的 `chatNativeSubagents` 验证实际窗口、子会话显示和只读保护，截图为 `native-subagents.png`。自检使用临时记录与 shell，不提交模型任务，结束时关闭测试窗口。

格式依据：[Claude 子智能体记录](https://code.claude.com/docs/en/sub-agents)、[Codex 协议](https://github.com/openai/codex/blob/main/codex-rs/protocol/src/protocol.rs)、[Pi 官方扩展示例](https://github.com/earendil-works/pi/blob/main/packages/coding-agent/examples/extensions/subagent/index.ts)，以及本机 Claude/CodeBuddy 的实际记录。

2026-11-25，Windows / i7-1165G7 / MyGo 0.10.0：空闲读取约 0.251 ms/op、504 B/op；1000 个子任务的元数据快照约 0.681 ms/op、139 KiB/op（仅变化时生成）；1000 个子任务的原生虚拟列表约 0.376 ms/测试帧、3.8 KiB/frame。这是 CPU 测试帧，不代表 GPU FPS。原生窗口自检通过，整个应用峰值工作集约 227 MiB、报告时 Go 堆约 36 MiB，包含窗口、Git、文件树和终端，不是本功能的净增量。

本轮新增解析/UI 测试、中文覆盖、`go vet ./...`、Windows 构建及原生窗口自检通过。本机只读样本中 Claude 的 4 个、CodeBuddy 的 2 个子会话均可读取。全套串行检查的桌面包有 `TestTaskStartErrorsLeaveTaskPending` 超时并报告临时目录占用；该用例单独复跑通过，其余包通过。首轮并行检查的 Git 历史用例超时和桌面包总时限也已单独复核；启用原生终端库的工作树用例通过。这里不将单项复跑等同于全套一次性通过。
