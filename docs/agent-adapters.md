# Agent 适配

Carrel 仍通过原有 CLI、真实 PTY 和 herdr-core 运行 Agent。`internal/agentregistry` 静态组装 `internal/agentadapters/<agent>`；公共服务按 `internal/agentapi` 中的可选能力调用，界面不再维护另一份支持列表。

```mermaid
flowchart LR
  UI[桌面 Native UI / 手机页面] --> Services[启动、会话索引、输入执行、用量缓存]
  Services --> Registry[静态 Registry]
  Registry --> Adapters[Claude / Codex / Pi / CodeBuddy / Antigravity / OpenCode / Gemini]
  Adapters --> Formats[CLI 参数与记录格式]
  Registry --> Decode[统一消息解码]
  Decode --> Desktop[桌面消息 / 上下文]
  Decode --> Phone[手机精简投影]
```

## 能力与职责

适配器提供启动/恢复参数、进程识别特征、额外目录与系统指令、会话来源和元数据、消息/上下文解码、输入编码与确认、命令和技能来源、工作状态与终端诊断、原生子 Agent、用量解析及受限生成。各能力独立可选；注册时检查不完整的组合，`Capabilities()` 从实际实现推导。

2026-11-29 核对结果：六种默认 Agent 均支持基础 Chat，但扩展能力不完全相同。下表表示 Carrel 已实现的能力，不代表 CLI 自身没有相应功能。

| Agent | 桌面/手机 Chat、搜索 | 发送确认 | 历史/恢复 | 工作状态 | 命令补全、模型/思考面板 | 终端错误识别 | 原生子会话 | 用量 | 受限生成 |
|---|---|---|---|---|---|---|---|---|---|
| Claude Code | 支持 | 支持（含排队） | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 |
| Codex | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 |
| Pi | 支持 | 支持 | 支持 | 支持 | 支持 | 支持 | 支持扩展记录 | 支持 | 支持 |
| CodeBuddy Code | 支持 | 支持 | 支持 | 支持 | 支持，思考入口依记录 | 支持 | 支持 | 支持 | 支持 |
| Antigravity CLI | 支持 | 支持 | 支持 | 步骤状态 | 未适配 | 未适配 | 未适配 | 支持 | 未适配 |
| OpenCode | 支持 | 支持 | 支持 | 支持 | 未适配 | 未适配 | 未适配 | 支持 | 未适配 |
| Gemini CLI（已退役） | 未适配 | 未适配 | 仅恢复参数 | 未适配 | 未适配 | 未适配 | 未适配 | 未适配 | 未适配 |

以上全部保留 CLI 启动/恢复定义；退役的 Gemini 不出现在新建菜单。未适配对话的 Agent 在手机上直接显示终端。能力字段是值类型，未变化的看板仍可直接比较；旧客户端忽略新字段，缺少字段的旧服务端保持原来的客户端行为。

共同能力还包括 Chat/Terminal 切换、提问导航、历史输入、中文多行发送、附件路径提交，以及 herdr-core 子终端和跨设备访问。原生子 Agent 是 CLI 自己的委派记录，与 herdr-core 子终端是两种能力。问卷采用公共屏幕解析器，只对已识别的布局开放操作；不能据此声称六种 CLI 的所有问卷都相同或都已实测。未适配的命令和设置可在 Terminal 操作。

模型与上下文只显示来源实际报告的值。Antigravity 读取 planner 的模型和输入/缓存 token；OpenCode 读取消息的模型、provider、variant 和输入/缓存 token。两者不推算未提供的上下文容量。Antigravity 的工具调用和结果没有可靠调用 ID，按记录顺序单独展示，不猜测配对；其 DONE 仅表示一个步骤结束，不据此宣称整个任务完成。

新增格式以本机 Antigravity CLI 1.5.18、OpenCode 2.4.2 的记录结构核对。Antigravity 优先使用 `brain/<id>/.system_generated/logs/transcript_full.jsonl`，缺少时使用 `transcript.jsonl`，过滤系统消息和内部输入；两种日志都缺少时保留 Terminal，源日志截断的内容无法恢复。OpenCode 只读 `opencode.db` 与 WAL，兼容 V1 的 message/part 和 V2 的 session_message 内嵌 content；两套表并存时保留各自的会话，同 ID 优先 V2。原生子会话不混入主目录；尚不重建 fork 继承或撤回后的活动分支。SQLite 记录使用带会话身份的内部定位串，不能作为普通文件路径打开。

“实现了能力”不意味着当前会话可以操作：会话文件可能尚未出现，CLI 版本或可见菜单可能不同，连接可能只读。公共执行器继续验证当前进程、会话代次、权限、可见菜单与输入确认；原生子 Agent 仍只读。生成器继续检查当前 CLI 帮助、禁用工具/MCP/hooks、限制输出、超时并终止进程树。

适配器不会创建定时器、监视器或后台进程。目录扫描、文件指纹、增量偏移、缓存、取消和调度由公共服务负责；解析状态由每个会话/文件的调用者持有。OpenCode 使用独立数据库读取能力，保留只读连接、WAL 指纹和水位，不强行套用 JSONL。Codex 的操作系统句柄探测仍在 `agentproc`，只承认实际持有可写 rollout 文件的进程，避免放宽会话身份判断。

`Transcript` 是非文件存储的可选接口：元数据索引、单记录懒读、变更指纹及发送水位。OpenCode Chat 每批最多 128 个消息记录、约 2 MiB，单记录上限 16 MiB；更新或删除记录会重建视图索引，但未变化正文复用缓存。空闲只检查数据库/WAL 指纹，不读正文；搜索检查点按会话记录版本恢复，其他会话的写入不会导致当前会话正文重新索引。手机/活动读取最近最多 128 条源记录并受字节窗口约束。所有查询只读、带超时；没有新增定时器或常驻数据库连接。

## 接入新 Agent

1. 在 `internal/agentadapters/<id>` 实现 `Adapter() agentapi.Adapter`，给出稳定 ID、显示名和 CLI 定义。已有名称作为别名兼容；历史会话和配置中的显示名不做批量改写。
2. 只填写已实现且验证过的能力。JSONL 会话实现 `Sources/Match/Update`；索引型存储实现 `Index`；用量可选 JSONL `Decode` 或 `Database`。新根目录通过 `Root` 返回，测试/显式覆盖可用 `agents.Roots.ByID`，既有字段继续兼容。
3. 在 `agentregistry` 的组合入口增加一次注册。不要在公共服务里增加按 Agent 名称分支，也不要修改已经注册的定义或在闭包中保存会话状态。
4. 用真实格式的匿名记录/模拟 CLI 覆盖恢复、半行、错误、状态、输入确认和不支持的情况。桌面继续使用 `ui.NewTester`；CLI 参数或菜单变化需补版本/布局证据。

`registry_test.go` 使用仅在测试中注册的新 Agent，验证统一解码与手机投影、别名、缺失能力、独立上下文、注册数据隔离，以及查询零分配。已有会话/用量缓存保留字段形状和版本，账单去重键与会话键保持原样。

## 验证

2026-11-29 新增适配验收：匿名 V1/V2 SQLite、Antigravity JSONL 样本覆盖系统记录过滤、正文懒读、流式改写/删除、WAL 变化、检查点恢复、16 MiB 上限、取消和只读连接。`ui.NewTester` 验证六种默认 Agent 的输入历史/Esc，以及两种新增 Agent 的中文多行发送、记录确认和过期进程保护；Noise 加密连接验证两者历史读取。未向真实 Agent 提交模型任务。

核心 `agentregistry/agents/conversationsearch/remote` race、`go vet ./...` 和 Windows 构建通过。原生窗口自检验证 ConPTY、Chat/Terminal 切换、活动和正常退出。完整测试初跑发现旧测试把 OpenCode 当作无会话索引、并把 Chat 能力当作终端诊断能力；按独立能力修正测试前提后补跑相关回归，其余包初跑通过。报告位于 `artifacts/new-chat-*.log` 和 `artifacts/new-chat-native/smoke.json`，不提交。

OpenCode 空闲索引基准为约 0.123 ms/op、848 B/op、12 次分配（Windows / i7-1165G7）；测试断言空闲正文读取为零。此数据包含路径解析与数据库/WAL stat，非渲染帧率；不增加周期任务。

相关命令（Windows）：

```powershell
$env:GOFLAGS='-tags=mygo_nowebview'
$env:MYGO_GHOSTTY_VT=(Resolve-Path 'dist/windows-amd64/ghostty-vt.dll').Path
go test ./... -count=1 -timeout 15m
go test -race ./internal/agentregistry ./internal/agents ./internal/usage ./internal/agentexec ./internal/remote
go vet ./...
go tool mygo build -skip-installer
```

性能验收：没有新增轮询；未变化的记录零正文读取；空闲 Chat/Activity/子 Agent 索引不增加分配；未变化看板保持零分配。基线、复测、测试及原生自检结果保存在 `artifacts/agent-adapters-20261128/`，该目录不提交。

2026-11-28 验证通过：完整测试（包括原生桌面）、上述五个核心包的 race 检查、`go vet ./...` 和 Windows 构建。原生自检确认可见窗口、ConPTY 往返、Chat/Terminal 切换、活动、只读子 Agent、最小化更新与正常退出，`webview=false`；报告为 `native/report/smoke.json`。ego-browser 在 390×844 页面验证未支持 Chat 时打开真实终端、识别出支持 Chat 的 Agent 后恢复标签栏；测试页面和本地服务器已关闭。

无并行测试负载的两次基准采样（`after-isolated.txt`）：

| 项目 | 重构前分配 | 重构后分配 | 重构后耗时 |
|---|---|---|---|
| Activity 空闲 | 488 B / 4 次 | 488 B / 4 次 | 72–74 µs |
| Chat 索引空闲 | 488 B / 4 次 | 488 B / 4 次 | 68–85 µs |
| 子 Agent 空闲 | 504 B / 4 次 | 504 B / 4 次 | 86–127 µs |
| 用量热扫描 | 约 446–447 KB / 1049 次 | 约 446–447 KB / 1050 次 | 1.28–1.60 ms |
| 1000 条未变化看板 | 0 B / 0 次 | 0 B / 0 次 | 18.8–21.4 µs |

耗时存在机器负载波动，这些采样未显示明显性能退化；不是跨机器的速度保证。注册表查询不访问磁盘，测试确认查询与能力计算为零分配。
