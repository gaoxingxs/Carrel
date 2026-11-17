# 四象限待办

项目列表上方的 **Tasks / 待办** 打开全局面板。Windows/Linux 用 Ctrl+Shift+D，macOS 用 ⌘D；关闭面板回到原工作区。界面为 MyGo 原生控件。

记录时不要求选择项目。输入标题、选颜色、回车即可添加；也可用象限右上角的加号填写标题和详情。标题可以拖到另一象限，操作菜单也能调整优先级。点击标题编辑，勾选完成；打开“显示已完成”可恢复。搜索匹配标题和详情。

点击 **Start / 开始**，选择项目、Agent、分支及起点。默认从项目主目录的 HEAD 开始，分支自动生成 `task/<标题摘要>-<任务ID前8位>`。确认后在数据目录中创建 worktree，再启动原生 Agent 终端，任务标题和详情组成一条初始消息。非 Git 项目、空仓库、错误起点、重名分支和未安装的 CLI 会显示错误，任务保持待办。

已启动任务的主操作改为“打开工作区”，可以找回对应终端或历史会话。若分配了 worktree 但 Agent 未能启动，重试复用原工作树和其中的修改。完成或移除待办不会停止 Agent、合并代码或删除工作树；工作树沿用现有管理入口。

## 参考与取舍

调研日期：2026-11-17。

- 用户提供的四象限截图：采用顶部快速记录、四种低饱和底色、卡片勾选完成及象限独立滚动。
- [TickTick 官方四象限演示](https://www.youtube.com/watch?v=AVSkgbUChIo)：确认支持象限内直接创建、拖动修改优先级及打开任务编辑。Carrel 采用直接指定象限，不增加日期和过滤规则系统。
- [Vibe Kanban 创建工作区](https://vibekanban.com/docs/workspaces/creating-workspaces)：借鉴开始执行时选择项目、目标分支、自动生成独立工作分支的流程。Carrel 默认不运行额外 setup 脚本；未提交修改不复制，项目之外的附加目录仍共享，在开始弹窗中说明。
- 本地 `D:\dev\code\other\codeg\src\components\tasks\task-actions.ts`、`task-editor-dialog.tsx`、`task-restart-guard.ts`：参考每个状态提供一个主要操作、执行前选择上下文、避免重复启动的处理。Carrel 保留轻量待办模型，执行状态由原有 Agent 终端显示，完成由用户决定。

## 实现与开销

- `workspace.json` 中增加可选 `tasks` 字段，兼容既有数据。保存快照复制任务切片，继续使用现有后台、合并、原子写盘流程；数据迁移同步重映射任务的工作树路径。
- 分组与搜索结果在任务或过滤条件改变时重建，稳定帧不扫描全部任务。四个 `ui.List` 只构建可见卡片。
- 只记录任务不创建终端、worktree、文件监听器或定时器。Git 查询、创建工作树及命令准备在后台进行，结果回主线程更新；执行复用既有终端上限和监听机制。
- 同一时间只允许一个工作树创建操作；进行中按钮禁用，Escape 不会掩盖正在创建的任务。任务 ID 决定分配路径，可恢复创建后尚未来得及保存关联的工作树。
- 初始消息作为单一参数传递；Windows npm 的 `.cmd` 启动器改用相邻 `.ps1`，避免经批处理解释任务文本。仅有 `.cmd/.bat` 的自定义命令需要在设置中改为可执行文件或 PowerShell 脚本。Agent 的信任、登录及权限交互继续由原生终端处理。

## 验证

`internal/desktop/tasks_test.go` 覆盖快速添加、编辑、完成/恢复、真实拖动、搜索、持久化、错误起点、缺少 CLI、重复点击、失败重试保留修改、中文多行参数、Windows 启动脚本、原生终端工作目录、完成不删除工作树，以及看待办时不误标记后台终端为已读。执行测试用当前测试程序模拟 Agent，不调用模型。另有数据目录迁移回归。

`TestTasksNativeScreens` 输出深色、浅色、1000×640 最小窗口及开始弹窗截图到 `artifacts/`。`CARREL_SMOKE_TASKS=1` 可在现有 `--smoke` 自检中额外捕获原生待办窗口。

性能基准：`go test -tags=mygo_nowebview ./internal/desktop -run '^$' -bench '^BenchmarkTasks$' -benchtime=1s`。MyGo 0.9.2 / Windows / Intel i7-1165G7 / 1440×900 的单次测量：1000 条约 0.61 ms/帧、12,732 B/帧；10000 条约 1.33 ms/帧、12,931 B/帧；关闭面板约 0.24–0.60 ms/帧。数据为本机 headless 原生绘制测试，受环境波动影响，非所有设备的保证，也不包含 Agent 子进程开销。

原生窗口自检：`artifacts/task-smoke-20261117-115951/report/`。ConPTY 回显、可见原生窗口、无 WebView 均通过，进程退出码 0。该次样本 Go 堆约 16.2 MiB，应用工作集峰值约 109.2 MiB（包含原生 UI、字体和终端，不包含子进程）。自检使用独立数据目录，测试窗口已关闭。

合入 MyGo 0.9.2 后，`go test -tags=mygo_nowebview ./... -count=1` 完整回归通过。main 已修正手机页面测试，将 stderr 警告与 JSON 输出分开，无需再禁用 Node 警告。最新原生窗口自检与性能基准位于 `artifacts/merge-tasks-0.9.2/`，验收结果见 `VERIFICATION.md`。
