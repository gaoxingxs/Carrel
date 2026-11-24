# 本地用量统计

侧栏 **Usage / 用量** 汇总六个默认智能体的本地记录：Claude Code、Codex、Antigravity CLI、CodeBuddy Code、Pi、OpenCode。无需代理，不请求云端账单，不启动 Agent。界面使用 MyGo v0.9.2 Native UI，支持英文与简体中文、浅色与深色主题。

**设置 → 外观 → 文字大小** 调整整个界面的文字：较小、小、默认、大、较大五档（基准 12–16，默认 14），侧栏、标签、对话、菜单和对话框一起缩放，层级不变；终端字号仍在同页单独设置。

可按今天、7 / 30 / 90 天、智能体、项目和模型筛选。页面展示处理 Token 总量、请求与会话数、输入与输出、缓存命中率、费用估算、每日趋势、模型排行和会话列表。悬停查看口径；Sources 查看各来源，数据提示显示读取异常。项目归属覆盖主目录、附加目录及已登记工作树，嵌套时优先匹配最长目录。

![深色原生统计页，数值为布局测试样例](../artifacts/usage-dark.png)

## 调研依据与取舍

调研日期：2026-11-17。以下 `main` 链接对应调研时读取的源码，后续上游更新可能改变内容。Carrel 独立实现解析与原生界面。

| 项目 | 观察 | Carrel 首版采用 |
| --- | --- | --- |
| [codeg](https://github.com/spacering-net/codeg) | [用量模块](https://github.com/spacering-net/codeg/blob/main/src-tauri/src/commands/token_usage.rs)维护统计版本、后台同步、Claude 去重、Codex 增量与子智能体统计 | 独立标准事件、解析缓存版本、单 worker；不把扫描放到绘制线程 |
| [CC Switch](https://github.com/farion1231/cc-switch/blob/main/docs/user-manual/en/4-proxy/4.4-usage.md) | 支持直接读取本地日志；[扫描实现](https://github.com/farion1231/cc-switch/blob/main/src-tauri/src/services/session_usage.rs)处理字节游标、边界指纹和未完成行 | 增量 JSONL、尾行重试、源文件只读、缓存命中率按 Token 加权 |
| [CC Switch · Codex](https://github.com/farion1231/cc-switch/blob/main/src-tauri/src/services/session_usage_codex.rs) | 新响应记录和累计快照可能同时存在；分叉可携带继承历史 | 响应 ID 去重，快照扣除已记响应，识别 `history_base` |
| [CC Switch · OpenCode](https://github.com/farion1231/cc-switch/blob/main/src-tauri/src/services/session_usage_opencode.rs) | V2 与旧表可能并存；WAL 中有新记录；推理输出独立存储 | 优先 V2、只读 SQLite、完成状态判定、输出加推理 |
| [CC Switch · Antigravity](https://github.com/farion1231/cc-switch/blob/main/src-tauri/src/services/session_usage_agy.rs) | 全量 transcript 中已完成 planner step 带 Token 数据 | 只读 `transcript_full.jsonl`，按 step 去重，缺模型显示 Unknown |
| [ccusage](https://github.com/ccusage/ccusage)、[文档](https://ccusage.com) | 本地日志可生成离线用量报告；费用依赖定价口径 | 用量与费用分离；显示计价覆盖率，未知价格留空 |
| [tokscale](https://github.com/junhoyeo/tokscale) | 多来源归一化、稳定消息身份与持久缓存有助于避免重复计数 | 保存已观察到的计数、按稳定 ID 合并；文件重写给出提示 |

选择本地分析是因为六种工具已经保留可用的统计元数据。代理抓取会增加运行链路和配置负担；服务端账单接口也不能补全所有工具。首版的边界是“本机留下的用量记录”，不表示账号配额、订阅剩余额度或实际付款金额。

## 六种数据来源

路径中的 `~` 为用户主目录；环境变量与已有会话发现模块保持一致。

| 默认智能体 | 路径 / 覆盖 | 主要处理 |
| --- | --- | --- |
| Claude Code | `${CLAUDE_CONFIG_DIR:-~/.claude}/projects/**/*.jsonl`，含子智能体 | assistant 消息 ID / request ID 合并流式更新；四类 Token 分开 |
| Codex | `${CODEX_HOME:-~/.codex}/{sessions,archived_sessions}/**/rollout-*.jsonl` | 累计值差分、重置、响应记录配对、分叉继承、归档去重 |
| Antigravity CLI | `${ANTIGRAVITY_GEMINI_DIR:-~/.gemini}/antigravity-cli/brain/<session>/.system_generated/logs/transcript_full.jsonl` | `DONE` 的 `PLANNER_RESPONSE`，按 step ID 合并；从本地索引补充目录 |
| CodeBuddy Code | `${CODEBUDDY_CONFIG_DIR:-~/.codebuddy}/projects/**/*.jsonl` | 根层消息和工具响应携带用量；按 `providerData.messageId` 合并；输入扣除缓存 |
| Pi | `${PI_CODING_AGENT_DIR:-~/.pi/agent}/sessions/**/*.jsonl` | assistant entry ID 去重，四类 Token，CLI 已记录的费用 |
| OpenCode | `${XDG_DATA_HOME:-~/.local/share}/opencode/opencode.db` | V2 `session_v2` / `session_message`；无 V2 才读 V1 `session` / `message` |

界面始终列出六个来源；没有记录时显示零条。Gemini CLI 已在项目默认列表中退役，不属于这六种默认智能体。自定义 Agent 不自动套用其他格式。

本机验证读到了 Claude、Codex、CodeBuddy、Pi 和 OpenCode 的用量。Antigravity 的本机全量 transcript 只有用户输入，没有已完成用量，实际显示零；其计数逻辑使用格式样本测试验证，不能把“适配已实现”理解为“这台机器有它的消费记录”。OpenCode 的本机实际路径由 `XDG_DATA_HOME` 指向，V1、V2 表并存，旧 V1 已冻结。

## 统计口径

- **总 Token** = 新输入 + 输出 + 缓存读取 + 缓存写入，四类互斥。Codex、CodeBuddy 的输入包含缓存，归一化时先扣除；Claude、Pi、Antigravity 的分桶分别读取。
- **推理 Token** 是输出的子集，不在总量中再次相加。OpenCode 源数据将可见输出与推理分开，因此归一化输出时合并二者。
- **缓存命中率** = 缓存读取 /（新输入 + 缓存读取 + 缓存写入）。汇总分子分母后计算，不平均各请求百分比。
- **请求数** 是去重后带非零用量的统计事件数，不是用户消息数、工具调用数或 HTTP 请求次数。旧 Codex 缺少逐响应记录时，用累计快照的增量作为事件，无法保证与服务端请求次数一一对应。
- **时间范围** 按系统本地日历，开始包含、结束不包含。今天从本地零点开始；7 天含今天。日切换使用日历加减，避免夏令时下固定 24 小时偏移。流式更新保留最早时间。
- **费用** 使用精确模型名匹配的本地 USD / 百万 Token 单价，四类分开设置；本地设置优先于 CLI 自带估算。没有本地价格时使用可用的 CLI 金额，其他显示 `—`。首版不下载价格表，不猜测别名，不区分同名模型的不同网关价格。Pi 的无明确来源零费用不当作免费。
- **计价覆盖率** = 已计价事件 Token / 全部 Token。只给已知部分求费用总和；不能把部分估算当作全量账单。

Claude 的同一消息、CodeBuddy 的同一响应、Antigravity 的同一步骤按各计数最大值合并。复制或归档文件按稳定身份全局合并。Codex 累计快照不直接累加，并扣除新格式中已经统计的响应记录。

JSONL 原地重写后保留此前已观察到的计数，并提示用户，避免压缩历史后总量骤降。这也意味着源文件对历史计数的下调不会自动冲减。删除整个源文件则从当前汇总移除；落盘缓存不会主动清扫。OpenCode 用源库当前记录更新或删除计数；更新时间回退或 V1→V2 切换触发重新导入。

## 性能与数据存放

打开用量页才建索引；应用启动不扫描用量。一个后台 worker 顺序读取、解析和聚合，主线程只接收结果。切换筛选合并为待处理请求，过期结果不覆盖新筛选；扫描中的筛选会使用刚读完的数据。关闭页面取消任务并释放原始事件和文件索引，保留汇总用于界面状态。

仅在页面可见且窗口有焦点时，每 10 秒检查一次变化。无变化 JSONL 通过大小与 mtime 跳过正文；追加检查头部和游标边界各至多 4 KiB，只消费完整换行记录。单行最大 8 MiB，超限或损坏数据记录提示，后续有效记录继续解析。扫描固定已知目录，限制深度并跳过符号链接和 `tool-results`。

OpenCode 同时检查数据库与 WAL 的大小和 mtime。变化后以 `time_updated` 水位加 1 秒重叠窗口查询完成的 assistant / compaction，另扫描 ID 处理删除。一次只读事务保证本轮查询一致；连接限制为 1，SQLite 页缓存 2 MiB，忙等待 200 ms，查询总超时 30 秒。SQL 仅返回计价字段；SQLite 自身仍需解析源 JSON。纯 Go SQLite 增加了二进制体积，换取无需 CGO 或系统 SQLite DLL。

缓存位于 Carrel 数据目录的 `usage/index/*.gz`，带解析版本；损坏或旧版本自动重新读取来源。单价位于 `usage/prices.json`，随数据目录迁移。缓存含会话身份、路径、时间、模型和统计数，不保存 prompt、回答、工具输出或凭据。

### 实测

Windows amd64，Intel Core i7-1165G7 @ 2.80 GHz，2026-11-17。数字为本机样本，不是所有设备的保证。

| 场景 | 数据 / 时间 |
| --- | --- |
| 六来源本地数据，最终复测 | 340 个文件，44,922 条统计事件；扫描期间仍有日志追加 |
| 最终测试版首次导入 | 17.112 秒；此前一轮 23.070 秒 |
| 最终发布版原生窗口首次导入 | 14.098 秒；默认 30 天筛选显示 26,782 条事件 |
| 无变化热扫描，此前稳定样本 | 169.137 ms |
| 最终增量扫描，2 个文件追加 | 308.478 ms，读取 212,349 字节 |
| 最终重启后从缓存恢复 | 530.804 ms |
| 最终测试版首次逻辑读取字节数 | 620,544,836 字节，约 592 MiB |
| 热扫描 / 缓存恢复的源内容读取 | 0 字节；仍有目录、文件属性和本地缓存读取 |
| 10,000 事件的页面绘制基准 | 0.617 ms / 帧，19,177 B / 次，925 allocs / 次 |
| 1,000 事件单文件热索引基准 | 2.343 ms / 次，445,865 B / 次，1,049 allocs / 次 |
| Windows 发布可执行文件 | 24,411,136 字节，约 23.3 MiB，不含同目录运行资源 |
| 原生窗口进程，导入前稳定工作集 | 约 101.7 MiB，含一个 Shell 终端 |
| 原生窗口进程，首次导入峰值工作集 | 约 165.9 MiB，峰值私有字节约 188.0 MiB |
| 原生窗口进程，导入结束 | 工作集约 162.3 MiB，Go 堆约 57.4 MiB |

逻辑读取字节数包含 JSONL 读取和 SQL 投影结果，不是物理磁盘 I/O；源 SQLite 文件约 541 MB。无变化扫描仍要合并、排序和聚合事件，成本随历史事件数量增长。首次导入实测约 14–23 秒，目前显示加载状态，尚无逐来源进度和部分结果；后续优化应优先处理这一等待。不同轮次受活动日志和系统缓存影响，不将耗时差异归因于单项优化。

工作集是整个 Carrel 进程的采样值，包含窗口、字体、终端与统计页，不含 Shell / Agent 子进程。导入前后差值不能直接当作索引的精确内存成本。原生自检退出码 0、PTY 回显成功、窗口可见、无 WebView、六来源加载完成且诊断数为 0；窗口已自动关闭。

### 验证与复现

`go test ./... -count=1` 与 `go vet ./...` 通过。覆盖了六种适配器、重复和流式事件、跨日、追加与半行、缓存重启、原地重写、归档、子智能体、Codex 双格式、OpenCode V1/V2/WAL/完成状态/删除/只读、数据库恢复旧版本、筛选竞态、单价保存及数据迁移。原生 UI 使用 `ui.NewTester`，渲染浅色、深色和紧凑布局。

```powershell
go test ./internal/usage ./internal/desktop -run 'TestUsage|TestOpenCode|TestReadOnly' -count=1
go test ./internal/desktop -run '^$' -bench BenchmarkUsageFrame -benchmem
go test ./internal/usage -run '^$' -bench BenchmarkWarmIndex -benchmem

# 只读本机日志，缓存使用测试临时目录
$env:CARREL_TEST_LOCAL_USAGE = '1'
go test ./internal/usage -run TestLocalUsageProfile -v -count=1

# 真实窗口、PTY 回显、用量页和退出验证；不执行 Agent
$env:CARREL_SMOKE_USAGE = '1'
.\scripts\verify.ps1
```

截图与报告在 `artifacts/`，不纳入 Git。`usage-{dark,light,compact}.png` 使用明确的样例模型和数据验证布局；真实窗口截图、统计和性能采样在 `artifacts/usage-verification/`。

## 已知边界

- 统计以 CLI 写出的字段为准；未记录、已删除或旧版本不提供的用量无法还原。
- Antigravity 旧记录可能缺模型；显示 Unknown，不从当前设置推断历史模型。
- OpenCode 首版支持 SQLite V1/V2，不读更早的独立 JSON 存储。回填记录必须更新 `time_updated`；任意修改旧行但保留旧时间可能被水位跳过。
- Codex 的继承元数据、原始 turn ID 或 response ID 缺失时，无法保证识别所有手工复制的分叉历史。
- 文件大小与 mtime 均不变的外部修改无法发现；追加检测使用局部指纹，不是每轮对整个文件做哈希。
- 首次导入仍是全历史扫描，尚无按日期分区索引。SQLite 读取不写源记录、不做 checkpoint，但持久化 WAL 的 SQLite 读取可能使用数据库旁的共享内存协调文件。
- 本轮在 Windows 实机验收；其他平台未作原生窗口实测。
