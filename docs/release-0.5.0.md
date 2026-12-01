# Carrel 0.5.0 发布验证

发布范围为上次已发布的 `v0.3.1` 到 `v0.5.0`。版本配置与两份 Windows 资源同步更新；MyGo 保持 0.10.0。Release 正文由提交尾注生成，中文在前、英文在后。

## 本地检查

- 发布工具 10 项测试、手机通知与推送 JavaScript 测试、改动的手机脚本语法检查通过。
- 全量测试补查出 Shell 标签缺少中文，以及 Git 曲线像素测试使用旧的绝对坐标。已补译，曲线测试改为根据实际行位置和当前配色检查；任务启动测试改为等待完整 JSON，避免读到刚创建的空文件。这些定向测试均通过，最终全量验收由干净检出的五平台流水线执行。
- 已跟踪 Go 文件格式检查及主程序、`internal`、`tools` 的 `go vet` 通过。
- 发布前复现 `TestPhoneNewActivityStartsWithoutPaint` 失败：手机看板的缓存签名遗漏活动摘要变化。修复后，同一回归覆盖最小化期间的首次摘要、下一轮回复和移除来源后的摘要清除，并通过验证。失效标记仅在主线程更新。
- Windows 原生构建及实机 smoke 通过：可见原生窗口、真实 PTY 往返、最小化后台更新、Chat/Terminal 切换、活动摘要、进程退出；`webview=false`。该自检只启动 Shell 和合成记录，不运行 Agent 任务。测试窗口已关闭。
- 本地 PTY 就绪时间 3655 ms，包含用户 PowerShell 启动配置加载时间。该值只作记录，不作为跨版本性能结论。
- Windows 安装包 `7z t` 及便携 ZIP 逐文件 SHA-256 核对通过；EXE 产品版本为 0.5.0。EXE 29,127,680 字节，安装包 10,021,423 字节，便携 ZIP 13,156,841 字节。正式下载包以 Actions 产物及其校验值为准。

本地已有安装的 Carrel，因此本次没有运行会覆盖当前安装登记的安装/卸载脚本。已有忽略目录 `artifacts/phone-notification-merge-baseline` 包含不完整的 Go 源码快照，直接在工作区执行 `go test ./...` 会包含它；本地检查限定真实源码包，正式全量检查使用 Actions 的干净检出。

## 性能与资源开销

同机 Windows amd64、Intel i7-1165G7、Go 1.27.3，使用同一终端 DLL；基线取 `git archive v0.3.1`，每项运行三次、每次 1 秒。

| 基准 | 0.3.1 | 0.5.0 |
| --- | --- | --- |
| 100 个会话、手机看板未变化 | 313 allocs/op，约 105 KB/op | 0 allocs/op，23–72 B/op |
| 1000 会话原生 UI | 181 allocs/op | 165 allocs/op |
| 稳定状态变更列表 | 0 allocs/op | 0 allocs/op |

本轮有全量测试同时运行，耗时波动明显：手机同步 232–273 µs/op → 28–59 µs/op，1000 会话 UI 0.98–1.43 ms/op → 0.98–1.69 ms/op，稳定变更列表 5.2–5.8 ns/op → 10.1–12.4 ns/op。分配数量降低，但不能用这轮耗时判定 UI 提速或回退。

手机看板仍逐个读取内存中的会话状态，无变化时跳过完整看板构造；活动修复增加一个版本计数和一次签名混入，不增加轮询、线程或 I/O。手机公开静态资源使用最佳级别 Gzip，每个进程首次访问时压缩一次并保留压缩缓存，会增加一次性 CPU 工作；会话密文和请求内容不进入该缓存。资源压缩及离线缓存不引入桌面 WebView。

验收要求是五个原生目标测试全部通过，十个下载包完整且 SHA-256 一致，各目标保留 UI 基准和包大小记录。发布工作流沿用最多三个并行构建、每个目标构建一次、压缩包上传不再二次压缩和七天 artifact 保留，不增加应用常驻开销。

## 正式发布验收

由 `.github/workflows/release.yml` 对同一提交构建 Windows amd64、Linux amd64/arm64、macOS Intel/Apple Silicon；各自执行完整 Go 测试、格式/vet、打包校验和 UI 基准。只有五个目标全部成功，汇总步骤才会创建并公开 Release。发布后检查版本标签提交、双语说明范围、十个包及统一 `SHA256SUMS.txt`，并复核 Windows 云端便携包的原生 smoke。

本地日志和自检输出位于忽略目录 `artifacts/release-0.5.0/`；正式测试结果和各平台 diagnostics 保存在对应 Actions 运行中。macOS 为 ad-hoc 签名，未做 Apple 公证；真实 iPhone Web Push 和安装差异仍按 `docs/phone-notifications.md` 验收。
