# 验收记录

## 每日用量合入 main 工作区（2026-11-29）

将 `feat/agy-daily-usage-panel` 的未提交改动合入 `main`（基于 `b1f557a`）。保留 main 的统一 Agent 适配层，来源／显示模型／耗时字段放入 `agentapi.UsageEvent`，日志来源由 Antigravity 适配器提供，数据库账本复用适配器的工作目录元数据。源 worktree 未改动；合并改动及仓库提交规则按用户要求提交，未推送。

- 用量、额度、中文文案、注册表测试与桌面 `TestDaily|TestUsage` 通过；新增回归覆盖日志缓存重载、数据库替代日志且不重复计数，以及缓存中的来源／项目归属／耗时保留。
- 完整 `go test -tags=mygo_nowebview ./... -count=1 -timeout=10m` 中其余包通过；桌面包的 `TestCommitGenerationDoesNotOverwriteChanges/error` 等待超时，随后在末尾 `TestWorktreeWatchesSharedNestedRefs` 运行期间触及整包 10 分钟上限。独立重跑这两个测试全部通过（提交信息生成 6 个场景约 20 秒，工作树监听约 3 秒）。不将该完整运行记为通过。
- `go vet -tags=mygo_nowebview ./...`、Windows 原生标签构建、OpenSpec 严格校验与 `git diff --check` 通过。
- Windows 原生自检通过：可见窗口、`webview=false`、ConPTY 往返、Chat/Terminal 切换；面板读取 15 个本地文件约 615 ms，0 个数据源错误，期间账本显示 153 次调用。当日无调用，额度状态为 `not-running`。测试进程退出码 0，窗口和 Shell 已退出。
- 可执行文件、原生截图及报告位于 `artifacts/daily-usage-merge/`；本轮未启动 Agent 任务。

## Antigravity 面板对齐修正（2026-11-27）

后续宽度反馈：弹窗由 920 收窄至 600 DIPs，收紧卡片字号与间距，窄窗口指标改为两列，导航允许换行。桌面 `TestDaily` 回归通过，中文／亮暗截图已更新；Windows 程序已重编译。表格纵横滚动、动画与右上角锚点测试继续通过。

针对「仅有额度查看、入口图标重复、缺少展开动画」的反馈，默认页面改为每日账本，补齐费用／调用／Token／缓存命中四项指标、7／30／全部历史、按模型堆叠费用图、账本合计／日均、每日明细与模型／会话下钻、组合筛选、缓存未命中估算，以及小时／日速度图和中位数比较。额度移到独立页，账本保留按进程隔离的周额度观测列。价格使用 2026-11-22 离线快照，本地配置优先，未知价格保持未知。

- 入口为独立仪表盘 SVG，与左下角柱状用量图标不同。动画由覆盖层外层持有，避免新建父节点跳过子节点入场；进入 180 ms、退出 130 ms。像素／位置断言验证进退动画，减少动态效果时无位移，退出副本不阻挡操作。
- `ui.NewTester` 验证日期／来源／模型／会话／缓存未命中筛选、7／30／全部历史、逐级下钻、退出取消、额度不可用／已保存快照、单进程观测隔离、亮暗中文渲染，以及 800×600 窗口的纵向账本滚动和横向明细时长列。截图在 `artifacts/daily-*.png`。
- `internal/usage`、`internal/quota`、`internal/i18n` 测试，桌面 `TestDaily|TestUsage`，`go vet -tags=mygo_nowebview ./...`、`git diff --check` 和 OpenSpec 严格校验通过。价格测试覆盖太平洋日期边界、版本隔离、别名与自定义覆盖；统计测试覆盖 400 天上限／周汇总守恒、跨午夜、筛选、未命中估算及样本不足／每日中位基准。
- 当前 Windows amd64、macOS arm64、Linux amd64 均通过正式标签构建（MyGo 0.10.0）。macOS/Linux 未实机验收，其额度采样仍明确不支持。
- 最终 Windows 原生自检：15 个本地文件、153 次期间调用，其中当日 152 次，0 个数据源错误；当天估算 $8.393863875、2 个测速模型。本轮 CLI 已退出，额度状态正确为 `not-running`。独立数据目录完整读取约 507 ms；可见原生窗口、ConPTY 往返通过，`webview=false`，退出码 0，测试窗口和 Shell 已退出。
- 修正后面板帧基准约 **1.16 ms／帧、20.1 KB／534 次分配**；1 万条调用后台构建账本约 **44.5 ms、29.4 MB**。本机 i7-1165G7 单次基准，不能视为跨机器保证；计算不在 UI 线程执行，关闭后停止轮询。

当前程序与真实窗口截图在 `artifacts/daily-usage/Carrel.exe`、`native-daily-usage.png`、`native-daily-calls.png`、`native-daily-speed.png`、`native-daily-quota.png`；自检数据在该目录的 `daily-usage-smoke.json` 与 `smoke.json`。未发送 Google／本地额度 RPC 请求、未启动 Agent 任务、未改系统权限、未提交代码。账号级总成本／额度预测仍不可验证，详细差异见 [统计口径](docs/antigravity-usage.md)。此前完整测试集未退出的限制保留如下，本轮未将其记为通过。

## Antigravity 每日用量（2026-11-27）

- 原生面板入口位于右上角文件管理器按钮左侧，按钮下方右对齐展开。`ui.NewTester` 验证外部点击／Esc 关闭、日期与来源筛选、明细、亮色／暗色／中文／紧凑布局、扫描取消和排队筛选。相关截图位于 `artifacts/daily-*.png`。
- `go test -tags=mygo_nowebview ./internal/usage ./internal/quota ./internal/i18n`、桌面 `TestDaily|TestUsage` 专项、`go vet -tags=mygo_nowebview ./...`、`git diff --check` 与 OpenSpec 严格校验通过。
- Windows amd64 正式标签构建、macOS arm64 与 Linux amd64 交叉编译通过。macOS／Linux 未实机运行，支持本地账本，额度读内存适配明确返回不支持；没有更改系统安全设置。
- Windows 独立数据目录自检：原生窗口可见、`webview=false`、ConPTY 往返通过，面板读取 152 次当日调用，0 个数据源错误，额度采样可用。测试窗口及 Shell 已退出。截图／报告位于 `artifacts/daily-usage/`，Windows 可执行文件为其中的 `Carrel.exe`。
- 只读实测：15 个源文件共 153 次调用；稳定文件复扫 36–37 ms、读取正文 0 字节。额度首次定位约 304–354 ms，复用位置约 12–16 ms（含进程发现）；面板帧基准约 0.58 ms、13.7 KB／269 次分配。均为本机 i7-1165G7 单次样本；面板关闭后停止轮询。
- 完整 `go test -tags=mygo_nowebview -p 2 -json -timeout=15m ./...` 未正常结束：测试子进程退出后 Go 主进程仍未返回，已终止该测试进程，**不将该全套运行记为通过**。其中文文案测试使用了编辑前构建，报告两条新增翻译缺失；补全后该包及功能专项均复测通过。原始输出保留在 `artifacts/daily-usage/tests.jsonl`。

额度数据来自已验证 Windows CLI 二进制的现有内存缓存；没有 Google 请求、本地额度 RPC、进程写入或 Agent 任务。日变化仅表示同一 CLI 进程观测区间内的百分点变化，不代表经核实的账号全天消耗。详细口径与限制见 [Antigravity 每日用量](docs/antigravity-usage.md)。

## 四象限待办合入 MyGo 0.9.2（2026-11-17）

将 `feat/todo` 的 `f4540b3` 与 main 的 `6e69b67` 合并验证。中文翻译表冲突保留双方新增文案；保留 main 的 MyGo 0.9.2、原生构建标签、后台 Diff、系统退出恢复及工作区交互改进。

- `go test -tags=mygo_nowebview ./... -count=1` 全部通过，设置 `MYGO_GHOSTTY_VT` 启用原生终端测试。包含待办交互、真实 Git 工作树、失败重试保留修改、初始消息参数、持久化和数据目录迁移回归。
- `go vet -tags=mygo_nowebview ./...`、Windows 原生正式构建、macOS arm64 交叉编译、格式及差异检查通过。
- 独立数据目录下 Windows 待办窗口及 ConPTY 自检通过，`visible=true`、`ptyRoundTrip=true`、`webview=false`，进程退出码 0；Go 堆约 17.0 MiB。测试窗口已关闭。
- `BenchmarkTasks` 单次本机抽测：1000 条约 0.61 ms/帧、12,732 B/帧；10000 条约 1.33 ms/帧、12,931 B/帧；关闭面板约 0.24–0.60 ms/帧。帧时间受环境波动影响，不作为跨设备性能保证。

日志、基准与原生截图位于 `artifacts/merge-tasks-0.9.2/`。执行测试使用测试程序模拟 Agent，没有运行实际 Agent 任务或外部 herdr-core 集成测试。

## 工作区交互改进合入 MyGo 0.9.2（2026-11-17）

将 `feat/some` 的 `22d7335` 合入已升级 MyGo 0.9.2 的 main。没有文本冲突；保留 main 的原生构建标签、后台 Diff 比较、系统退出恢复及终端退出期限。核对 0.9.2 源码后确认 Diff 分隔线仍持有帧内元素，保留弹窗退出时逐帧重建的兼容处理。

- `go test -tags=mygo_nowebview ./... -count=1` 全部通过，设置 `MYGO_GHOSTTY_VT` 启用原生终端测试；包含同名目录/文件、变更计数、折叠动画、重命名选区、图谱曲线及长分支标签回归。
- `go vet -tags=mygo_nowebview ./...`、`git diff --check`、Windows 原生正式构建及 macOS arm64 交叉编译通过。
- 独立数据目录下 Windows 窗口及 ConPTY 自检通过，`visible=true`、`ptyRoundTrip=true`、`webview=false`，进程退出码 0。测试窗口已关闭，用户原有 Carrel 保持运行。
- 1000 会话静止界面基准约 0.306 ms/次、5,508 B/次、141 次分配；单次本机采样，不代表不同机器或复杂终端画面的性能。

日志和自检截图在 `artifacts/merge-ui-0.9.2/`。没有运行 Agent 任务或外部 herdr-core 集成测试。

## MyGo 0.9.2 升级（2026-11-17）

Windows amd64、Intel i7-1165G7、Go 1.27.3。依赖升级至 MyGo 0.9.2；Windows 构建使用 `mygo_nowebview`，正式产物还包含 MyGo 的 `mygo_nodownload,mygo_noinspector` 标签，`CGO_ENABLED=0`。

| 检查 | 结果 |
| --- | --- |
| 全套测试 | 首轮 171 项通过、1 项终端启动等待超时、16 项跳过；失败项单独复测通过，随后桌面整包 93 项通过、12 项跳过 |
| 新增回归 | 系统退出备份、普通关闭取消、保留外部编辑、备份写入失败、数据目录迁移、大 Diff 首帧后台比较均通过；追加双终端共享退出期限测试通过（约 2 秒） |
| 静态检查与格式 | `go vet -tags=mygo_nowebview ./...`、gofmt、git diff --check 通过 |
| Windows 正式构建 | 主程序 19,723,264 字节；安装包 7,155,705 字节；终端 DLL 2,173,952 字节 |
| Windows 实机 | 原生窗口截图、ConPTY 往返、提示徽标、双启动单实例、关闭后重开通过 |
| 系统退出 | 向独立测试进程发送 WM_ENDSESSION 后，退出回调完成、窗口销毁、工作区写盘；随后测试工具结束消息循环，未实际注销系统 |
| macOS | darwin/arm64、CGO_ENABLED=0 交叉编译通过；尚无实机验收 |

未运行 Agent 任务、真实 herdr-core 集成或已安装 Agent CLI 检查。测试窗口与子进程均已清理；用户原先运行的 Carrel 保持运行。安装包已生成，未执行安装或卸载。

系统退出时，未保存内容流式、原子写入数据目录的 `recovery/<批次>/`，包含原路径清单；不覆盖项目文件。普通关闭仍可取消。6 万行 Diff 回归确认首帧进入后台比较，并在完成后正确显示增删统计。多终端退出共用一个 2 秒期限，超时后结束全部等待，避免阻塞后续单实例启动。

新日志、构建信息、窗口截图、性能采样和基准位于 [artifacts/mygo-0.9.2-upgrade](artifacts/mygo-0.9.2-upgrade)。窗口自检末段约 2.9 秒，平均工作集约 96.5 MiB、累计 CPU 增加约 0.141 秒，活跃 Go 堆约 14.0 MiB；这是单次本机样本，不含 Shell 子进程，也不是性能保证。

停止本次构建与窗口自检后，两个现有基准各采样三次（`-benchtime=2s`）：1000 会话帧耗时中位数 0.341 ms（0.306–0.473 ms）、4,923 B / 140 次分配；100 worktree 复杂工作区中位数 17.676 ms（11.690–20.838 ms）、338,127 B / 9,743 次分配。环境波动仍明显，不将前后样本解读为固定提升比例。

## 历史验收：MyGo 0.8.3

环境：Windows amd64，AMD Ryzen 5 5600H，Go 1.27.3，MyGo 0.8.3。以下保留旧版本构建的验收结果，不代表当前产物。

| 要求 | 验证证据 |
| --- | --- |
| Go + MyGo Native UI，无 WebView | `go.mod` 固定 v0.8.3；窗口使用 `ui.View`；真实窗口自检 `webview: false`；构建信息 `CGO_ENABLED=0` |
| 左侧工作区，主目录 + 多个附加/父目录 | 原生表单交互测试实际创建项目和附加目录；目录规范化、去重、中文路径、越界和符号链接测试 |
| 按时间排序的 Agent 会话，图标与名称 | 持久化与时间排序测试；原生列表截图；搜索、重命名、停止/重新启动、历史快照测试 |
| 中间真实终端 | Windows ConPTY 往返测试；原生终端彩色像素断言；英文/中文输入、进程退出与历史恢复测试；已安装 Claude Code / Codex 的 `--version` 在终端内成功执行 |
| 文件面板 | 实际文件读取、原生预览点击、大小限制、二进制判断与目录范围校验 |
| Git 变更 | 临时真实仓库执行修改、重命名、差异预览、暂存、取消暂存；新仓库取消暂存保留文件 |
| Git 图谱 | 创建真实分支与合并提交，验证双父提交关系；原生图谱截图 |
| 操作流畅、资源较少 | 列表虚拟化、按需加载、取消过期 Git 请求、合并文件事件；1000 会话界面重绘约 1.00 ms；可见窗口单空闲终端工作集约 56.8 MiB |
| 正常运行与退出 | `scripts/verify.ps1` 真实窗口自检；第二次启动退出并唤起首个窗口；测试结束确认无 Carrel 窗口/进程残留 |

已通过：`go test ./... -count=1`（开启终端动态库与本机 CLI 检查）、`go vet ./...`、MyGo Windows 正式构建。

当前包：`dist/Carrel-0.1.0-windows-amd64.zip`，约 6.56 MiB；解压后主程序约 13.4 MiB、终端 DLL 约 2.07 MiB。

性能采样中约 4.6 秒空闲区间增加约 0.078 秒累计 CPU 时间。工作集不包含 Shell/Agent 子进程。`ptyReadyMilliseconds` 包含自检主动等待，不能用作准确的启动耗时基准。

原始报告、截图和基准输出在 [artifacts/verification](artifacts/verification)。UI 截图还包括 [项目表单](artifacts/native-project-dialog.png)、[差异](artifacts/native-diff.png)、[图谱](artifacts/native-git-graph.png)。截图中的演示仓库和会话由测试生成，应用首次运行不会注入演示数据。

当前边界：Windows 已实测；macOS/Linux 尚未实测。Gemini/OpenCode 提供启动预设，本机未安装，未执行其实际运行测试。应用管理从工作台启动的会话，未批量导入其他 CLI 的既有会话；可使用各 CLI 的恢复参数打开它们。终端快照和 Agent 模型上下文分别由工作台和相应 CLI 管理。

## 2026-11-25 完整对话搜索

实现与性能见 [全文搜索](docs/search.md)。后台索引测试、原生 UI 搜索与导航测试、中文文案检查、`go vet -tags=mygo_nowebview ./...` 及 Windows 正式构建通过。

完整测试首轮发现两个搜索结果标签回归，已修复并定向验证；新搜索入口的名称变化已同步更新测试。除此之外，`TestChatNativePTYRoundTrip`、`TestChatNativePTYQuestionnaire` 在发送等待阶段超时，两项均在未修改基线 `cbf7275` 的独立工作树复现。其余回归测试已运行，不能将完整测试集写为全部通过。

原生窗口合成会话搜索自检通过，报告位于 `artifacts/search-verification/smoke.json`；测试窗口已关闭。搜索截图为 `artifacts/search-chat.png`、`artifacts/search-sidebar.png`、`artifacts/search-palette.png`。本轮没有向真实 Agent 提交任务。

合并到 `main`（合并前 `4b5adef`）时保留文件搜索、Agent 活动与 Git 功能。13 项相关原生 UI 回归、全文索引 / 会话解析 / 文案 / 文件搜索后端测试、`go vet -tags=mygo_nowebview ./...` 及 Windows 构建通过。上述两项 PTY 测试在合并结果和未修改的 `4b5adef` 上均于 `chat_test.go:503` 超时，未计为通过。
