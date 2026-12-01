# 手机通知

手机页面顶部的铃铛用于开启、关闭和测试通知。iPhone 需要 iOS 16.4 或以上、可信 HTTPS 地址，并通过“分享 → 添加到主屏幕”安装后从图标打开。权限只在点击“开启”时请求；被系统禁止后，按系统通知设置恢复权限，再回到 Carrel 重试。

固定 Tailscale HTTPS 地址的配置见 [手机访问隧道](phone-tunnels.md)。打开页面、配对和点击通知返回会话需要手机能访问电脑；电脑发送通知需要能访问浏览器推送服务。iPhone 推送由 Apple 的推送服务转交，无需 Carrel 云账号或 Apple 开发者账号。

## 状态与操作

- **已开启**：浏览器已授权且当前订阅与电脑持久保存的订阅一致。
- **正在确认／状态尚未确认**：请求尚未确认、连接中断或回执丢失。重连或点重试只查询状态，不盲目再发通知。
- **设置不一致**：选择开启或关闭以修复；刷新不自动重建浏览器订阅。
- **关闭**：先让电脑确认停止，再清理浏览器订阅。清理失败会单独提示；重试不会重新开启。
- **测试通知**：开启后主动点击发送，每设备 10 秒内最多一次新测试。测试忽略“正在看同一会话”的免打扰，但仍检查配对、订阅和限流。
- **推送服务已接收**：只表示供应商接受请求，实际是否显示以手机为准；不是手机送达或已读回执。系统专注模式、通知设置和网络可能影响展示。
- **发送结果未知**：网络错误时可能已经提交，因此不自动重发。先查看手机，再决定是否手动测试。

订阅过期（404／410）后停止向旧订阅发送，回到页面会看到需要重新开启。过期清理若遇到磁盘失败，本次运行仍隔离该订阅并报告失败；需恢复存储后完成清理，重启不能保证保留尚未落盘的隔离信息。重新开启时先清除过期浏览器订阅，再次点击才建立新订阅，保留系统要求的直接用户操作。旧请求的迟到结果不能删除新订阅。配对被撤销或通知被关闭后，尚未发送的任务取消；已经被推送服务接收的通知无法撤回。

## 何时提醒

桌面窗口在前台且正在查看对应会话时（包括分屏），暂停该会话的手机推送；回答时输入文字、切换题目和返回上一题不会继续打扰手机。打开会话也会取消尚未发送的提醒及重试，已经被推送服务接受的通知无法撤回。切到其他会话、总览、文件预览或最小化后，新事件恢复提醒，不补发已经看过的旧事件。

接收手机正查看对应会话详情时，只跳过该手机的提醒；列表页、其他会话或另一台手机的查看状态不会屏蔽该手机。隐藏、离开会话或断线会停止免打扰；未及时更新的前台证明最多保留 60 秒。不同来源、不同安装实例按各自配对身份判断。

手机事件使用已有 Agent 状态、铃声和可识别问题；等待审批／回答、完成、错误或需要关注会产生事件。不同 Agent 可提供的信号仍有差异，不额外扫描所有历史，也不推测缺失状态。重复信号会合并；同一运行实例出现新问题仍可提醒。已读标记本身不等于问题已经解决；桌面前台查看才暂停所有手机的该会话提醒，单台手机已读不会取消另一手机的提醒。

通知显示所属电脑与会话。点击后打开原来源并重新验证设备、服务运行期、会话运行实例、权限和当前问题。旧通知可以导航，不能向新进程提交旧答案。iPhone 的基本路径是点击通知进入页面处理，不依赖锁屏动作按钮。

## 协议与兼容

`push-status-v1` 是可选能力。`push` 带 `requestId`、字符串格式的 `pushRevision` 和 `sub`；服务端持久化后才返回 `push-state`，其中有 `serverEpoch`、字符串 `revision`、`digest`、`enabled` 和可选发送 `result`。订阅摘要由 endpoint、p256dh、auth、VAPID public key 的 JSON 字符串数组求 SHA-256 后 base64url 编码，仅用于本设备比对。

`push-status` 查询当前记录；可选 `testId` 查询已有测试结果，记录不在时返回未知。`push-test` 要求当前 revision；同 request ID 不重复发送。结果包含 `pending`、`accepted`、`failed` 或 `unknown`，以及安全错误码。返回信息及原生设备列表不泄漏完整 endpoint、auth 或 Authorization。

revision 比较避免两条连接的迟到写覆盖新选择；原子保存失败不发布内存订阅。旧客户端继续使用原 `push`／hello，只有保存成功且订阅发生变化才发首次测试。新页面连接旧目标时保留会话访问、说明无法核对通知并引导升级。原配对记录与 VAPID 私钥格式保持兼容。

## 发送与资源边界

通知无事件时不新增轮询、终端流或正文订阅，前台有效期复用已有页面 ping。发送最多 4 个并发 HTTP 请求，同一订阅最多 1 个；等待队列最多 128 项、每设备 8 项，最长等待 120 秒。相同设备／会话的未发送旧事件由新事件替换，其他超限和过期记录原因。

429／5xx 最多重试 2 次，默认等待 2／10 秒并加少量抖动，遵循 Retry-After 和剩余时效。延时重试不占 HTTP 并发。其他明确拒绝和可能已接收的网络未知结果不自动重试。HTTP 客户端超时 15 秒，任务 context 最长 20 秒且随服务关闭取消。

事件去重最多 4096 条、保留 1 小时；测试回执最多 64 条、保留 10 分钟。载荷先限制 UTF-8 正文与标题，必要时移除可选动作，保留路由身份；JSON 不超过 3072 字节，加密请求不超过 4096 字节。VAPID token 按服务来源、subject 和密钥复用，有效 12 小时、缓存最多 64 组；独立原子缓存支持重开复用，损坏可重建，403 不触发反复签发。容量不足时清理过期或已无订阅引用且签发超过一小时的记录，避免快速删除重建订阅导致频繁签发。

关闭 Carrel 或远程访问后不再生成新推送，取消未提交任务并回收发送 worker。重开复用有效订阅，但不回放旧队列。供应商的 3600 秒 TTL 只决定已接收请求可保留多久；不能据此承诺关闭后手机完全不再弹出已在途通知。

## 验收记录

2026-12-01：修复电脑上回答问题时手机持续推送。回归先复现 Codex 问答往返切题产生 5 次提醒，再验证前台回答期间不追加推送、分屏免打扰、打开会话取消延迟提醒、离开后仅提醒新事件。桌面通知相关测试、桌面问答与远程推送专项 race、`go vet` 和 Windows 构建通过。`ui.NewTester` 与模拟 CLI 的真实 ConPTY 问卷通过；隔离原生窗口验证渲染、Chat／Terminal 切换、PTY 往返和正常退出，报告在 `artifacts/phone-notification-fix/native-direct/`。没有发送真实手机推送或替换正在运行的安装版。修复复用已有焦点和会话状态，每个会话增加一个标记，取消队列后不在每帧重复扫描，也不新增轮询。

2026-11-29，Windows 本地验证。自动测试与 ego 均使用隔离数据目录和受控推送服务，没有修改真实 Tailscale Serve 配置、证书或用户配对数据，也没有运行真实 Agent 任务。

### 自动验证

以下命令通过：

```powershell
go test -race -tags=mygo_nowebview ./internal/remote -count=1 -timeout 5m
$env:MYGO_GHOSTTY_VT='D:/dev/code/other/agentdesk/dist/windows-amd64/ghostty-vt.dll'
go test -race -tags=mygo_nowebview ./internal/desktop -run 'Test(Phone|Status|QuestionObservation|DesktopSeen|LocalBell|Attention)' -count=1 -timeout 6m
node internal/remote/testdata/push.mjs
go vet -tags=mygo_nowebview ./internal/remote ./internal/desktop
go build -tags=mygo_nowebview -o artifacts/iphone-push-validation/Carrel.exe .
```

远程包完整竞态检查耗时 24.066 秒，桌面专项 113.986 秒。之后增加的“新问题取代在途重试”和环境／初始化状态修复，分别通过 `TestPush|TestPhonePush` 专项竞态检查及前端 fixture；查看快照边界通过 `TestPushVisibility|TestPhonePushState`。完整远程包包含实际 Noise 连接、二维码、Host／Origin、来源凭据隔离及通知路由测试；配对 URL 补测了本地 7391、默认 HTTPS 和自定义 HTTPS 8443，凭据仍仅在 fragment。桌面专项包含 `ui.NewTester` 手机设置操作及本机提醒回归。

新构建重新嵌入手机资源。隔离数据目录执行 `Carrel.exe --data ... --project ... --smoke ...`，原生窗口可见、真实 PTY 往返、关注徽标及进程正常退出通过，`webview=false`；报告为 `artifacts/iphone-push-validation/native/smoke.json`，PTY 就绪 3200 ms。本轮没有运行整个 desktop 套件或真实 Agent CLI 集成测试。

### 资源验收

命令：`CARREL_PUSH_PERF=1` 下运行 `go test -tags=mygo_nowebview ./internal/remote -run '^TestPushResourceAcceptance$' -count=1 -v -timeout 3m`。使用 20 个模拟订阅、1000 次事件和故意阻塞的推送服务，测量同机 Noise 输入与 ping 往返的 30 个样本 p95；它衡量服务输入路径，不是手机键盘或 UI 绘制延迟。

首次压测发现去重全表扫描造成 p95 增量约 62 ms，改为固定容量环形淘汰后通过。最终测得输入基线 0.554 ms、推送压力下 3.8379 ms，增量 **3.2839 ms**，低于 20 ms；等待队列 128、HTTP 并发峰值 4，每设备队列不超过 8。100 次启停前后 goroutine 为 3／2，GC 后堆分配为 1,888,344／1,862,496 字节；50 次时 2 个 goroutine、1,853,512 字节。无事件 60 秒未增加推送请求、peer、内容订阅或排队任务。通知逻辑复用已有事件与查看心跳，没有增加扫描器；该空闲测试不代表整机所有后台活动为零。

### ego 手机页面

使用 ego lite TaskSpace 79、390×844 视口，对真实手机页面和 Noise 协议进行操作。覆盖 HTTP 提示、主屏幕安装指引、权限拒绝／恢复、API 不支持、初始化失败、开启／关闭、服务接受／403 拒绝、断线重连、Alpha／Beta 切换以及关闭后的迟到结果。重连前后请求数保持 1；Alpha 已开启时 Beta 仍关闭，两个来源分别配对。通知面板按钮高度 44 px，页面无横向溢出。

浏览器发现并修复了手机按钮竖排，以及初始化失败被服务状态查询抹掉的问题。重连复验、迟到结果检查和修复后的初始化提示均留有脚本及截图：`artifacts/iphone-push-validation/ego/`，包括 `final-mobile-accepted.png`、`beta-disabled.png`、`offline.png`、`disabled-pending.png`、`rejected.png`、`install.png`、`denied.png`、`unsupported.png`、`init-failed.png`。测试窗口及全部 fixture 已关闭。

本验收注入了受控 Notification、PushManager、Service Worker API；HTTPS 使用本地自签名测试服务并仅在该测试页忽略证书错误。它验证界面、协议和状态隔离，不验证真实系统授权、浏览器订阅生成、可信证书、Apple 网络出口或 APNs 送达。未开启、离线、旧目标及迟到订阅回执另有自动 fixture 覆盖。

### 真实 iPhone：待完成

OpenSpec 任务 6.4 保留未完成。需要记录 iOS 版本、固定 Tailscale HTTPS 来源、主屏幕安装和直接点击授权，分别确认测试通知的服务接收与手机实际展示；还需用受控会话验证后台／锁屏关注事件、点击正确会话、权限拒绝后恢复，以及关闭／重开 Carrel。电脑页面或 Chromium 模拟结果不能替代这些证据。
