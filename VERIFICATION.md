# 验收记录

环境：Windows amd64，AMD Ryzen 5 5600H，Go 1.27.3，MyGo 0.8.3。以下结论仅针对当前本地构建。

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
| 正常运行与退出 | `scripts/verify.ps1` 真实窗口自检；第二次启动退出并唤起首个窗口；测试结束确认无 AgentDesk 窗口/进程残留 |

已通过：`go test ./... -count=1`（开启终端动态库与本机 CLI 检查）、`go vet ./...`、MyGo Windows 正式构建。

当前包：`dist/AgentDesk-0.1.0-windows-amd64.zip`，约 6.56 MiB；解压后主程序约 13.4 MiB、终端 DLL 约 2.07 MiB。

性能采样中约 4.6 秒空闲区间增加约 0.078 秒累计 CPU 时间。工作集不包含 Shell/Agent 子进程。`ptyReadyMilliseconds` 包含自检主动等待，不能用作准确的启动耗时基准。

原始报告、截图和基准输出在 [artifacts/verification](artifacts/verification)。UI 截图还包括 [项目表单](artifacts/native-project-dialog.png)、[差异](artifacts/native-diff.png)、[图谱](artifacts/native-git-graph.png)。截图中的演示仓库和会话由测试生成，应用首次运行不会注入演示数据。

当前边界：Windows 已实测；macOS/Linux 尚未实测。Gemini/OpenCode 提供启动预设，本机未安装，未执行其实际运行测试。应用管理从工作台启动的会话，未批量导入其他 CLI 的既有会话；可使用各 CLI 的恢复参数打开它们。终端快照和 Agent 模型上下文分别由工作台和相应 CLI 管理。
