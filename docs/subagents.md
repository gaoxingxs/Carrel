# herdr-core 子 Agent 与会话树

2026-11-25 调研和实现。本机验证版本：herdr-core 0.1.22、CodeBuddy Code 2.186.0；MyGo 保持项目原有 0.10.0。

## GitHub 调研

| 产品 | 确认的做法 | Carrel 采用的部分 |
| --- | --- | --- |
| [herdr-core](https://github.com/herdrdev/herdr-core) | `hc run --bg` 启动交互 CLI；`HC_TERMINAL_ID` 自动建立父子终端关系；`hc send`、`hc wait --children` 协作；父程序结束默认结束子程序 | 直接使用既有运行时、真实终端和父子生命周期 |
| [Herdr App](https://github.com/herdrdev/herdr-app) | 侧栏列出后台 worker 与状态，可打开 worker 终端；关窗口与结束进程分开处理 | 自动发现子终端，纳入同一会话列表，沿用 Terminal/Chat 和窗口恢复机制 |
| [pi-herdr-subagents](https://github.com/0xRichardH/pi-herdr-subagents) | 区分独立会话、仅父子关系、复制上下文；支持异步结果和继续给同一 worker 发消息 | 保存父子关系，允许继续进入子会话；首版由父 Agent 在任务中提供必要上下文，不自动复制聊天记录 |
| [Claude Code Agent Monitor](https://github.com/hoangsonww/Claude-Code-Agent-Monitor) | 会话、父子层级、工具活动与历史放在一起；结合 provider 记录与运行状态 | 将层级保存在会话模型中，绑定 CLI 聊天记录时迁移关系，避免重复条目 |

协议依据还包括本机 `hc schema`、`hc run --help`、`hc --skill` 和[官方命令说明](https://github.com/herdrdev/herdr-core/blob/master/docs/commands.md)。`terminal.parent` 表示独立终端；OSC 7501 的 `records` 是一个终端内的状态记录，不能当作独立子会话。

## 使用

运行中的 herdr-core Agent 会话右键选择“启动子 Agent”，选择 CLI、填写任务后启动。子 Agent 在父会话所在目录中工作，可以直接点击查看、输入、停止或恢复。项目有工作树时，层级是“项目 → 工作树 → 父会话 → 子会话”。跨工作树的会话保持各自目录分组。

Agent 自行通过 `hc run --bg` 启动的子终端也会自动出现，包括多层子终端。Claude Code、CodeBuddy、Pi 和未自行覆盖 developer instructions 的 Codex，会在启动提示中获知 `hc --skill`；已有自定义系统提示保持优先。没有该提示接口的 CLI，仍可从右键启动，或由用户要求它阅读 `hc --skill`。不会向项目写入提示文件或安装全局插件。

搜索子会话会显示父会话路径；父行箭头只折叠，不切换会话。停止父终端的生命周期由 core 管理，`--outlive-parent` 仍按 core 的约定生效。关闭 Carrel 窗口只分离终端。已结束的子会话保留关系和历史；若在窗口关闭期间结束，打开时通过 `terminal.read` 读取 core 保留的最终屏幕，以只读历史显示（此接口不保留原始颜色）。运行会话始终通过真实终端流交互。使用 `--rm` 的终端不保证能保留结束后的屏幕。

合入 main 时同步适配了全文搜索：会话名称结果保留父子缩进，正文命中不拆开父子路径；新增子会话或绑定聊天记录后会刷新搜索缓存。终端沿用 main 的手机与桌面尺寸协同机制。

子 Agent 的初始任务应注明范围、目录和汇报方式。界面启动会附加 `You are a subagent. Don't write memories.`，并要求未获明确授权时不得继续派生。父子共用目录不会自动获得文件隔离；需要隔离时由任务选择工作树。

## 实现与开销

- 每个 core 连接一个事件订阅。监听整个专用 core，按本数据空间的标签和真实父子关系确定归属；不同数据空间的标签是边界，不凭相同目录收养终端。
- 创建、结束、移除、标签及重新同步事件合并 120 ms 后刷新一次。输出、按键、状态更新不触发终端列表查询，不新增周期性 CLI 轮询。
- `Session.ParentID` 随 workspace.json 持久化；placeholder 绑定 provider 会话 ID 时迁移父子两侧引用。core 标签保存会话关联，恢复时重新核对。
- 树构建复用缓冲区，排序后 O(n)，带循环防护。可见行沿用虚拟列表。运行子终端使用 MyGo 原生终端和已有滚动历史上限；CLI 进程资源消耗取决于 Agent。
- Windows / i7-1165G7 本次测得：1000 个会话构树约 0.16 ms、稳定帧 0 次堆分配；既有 1000 会话整帧基准约 0.92 ms。数值不包含模型推理和 CLI 子进程开销。

## 验证

```powershell
$env:GOFLAGS = '-tags=mygo_nowebview'
go tool mygo build -skip-installer
$env:MYGO_GHOSTTY_VT = (Resolve-Path 'dist/windows-amd64/ghostty-vt.dll').Path
$env:CARREL_TEST_HC = '1'
go test ./internal/desktop -run 'TestCoreSubagents|TestCoreDescendants|TestCoreLineage|TestSessionTree|TestSubagentForm|TestCoreBrief' -count=1

# 本机 CBC 账户与默认模型，真实交互会话，仅回复测试标记
$env:CARREL_TEST_CBC = '1'
go test ./internal/desktop -run TestCBCSubagentInteractive -count=1 -v

go test ./internal/desktop -run '^$' -bench 'Benchmark(SubagentTree1000Sessions|NativeWorkspace1000Sessions)' -benchtime=1s
```

CBC 测试是显式开启的；普通测试不会调用模型。测试使用临时项目和独立 Carrel 数据目录，结束时关闭其终端，不修改用户项目。CBC 自己保存测试会话记录。原生会话树截图位于 `artifacts/subagent-tree.png`。

本次验证结果：

- 标准 `go test ./... -count=1`（`mygo_nowebview`，未启用原生终端集成环境变量）全部通过；`go vet ./...` 与 Windows 构建通过。
- 真实 herdr-core 子终端自动发现、父子退出、窗口恢复、快速结束后的历史读取连续三次通过。
- CBC 两个交互进程、真实聊天记录绑定、从子会话 Chat 发送后续消息、重开后保持父子关系通过。
- Windows 原生窗口自检通过：可见窗口、PTY 往返、Chat/Terminal 切换、活动显示及退出；报告 `artifacts/verification-subagents/smoke.json`。
- 启用全部原生集成测试时，现有 `TestChatNativePTYRoundTrip`、`TestChatNativePTYQuestionnaire`、`TestChatHerdrCoreQuestionnaire` 在等待聊天 fixture 的回执时超时；已用未修改的 HEAD 副本复核。这些模拟 CLI 用例的失败单独保留，不能将原生集成全套标为通过。
