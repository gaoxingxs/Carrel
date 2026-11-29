# 跨设备会话

本功能按 [cross-device-sessions 归档提案](../openspec/changes/archive/2026-11-29-cross-device-sessions/proposal.md) 实施，三份规格已同步至 `openspec/specs/`。桌面与手机已接入设备导航、Chat／终端、历史及新建／停止／恢复操作。用户于 2026-11-29 确认最后一项采用 ego 手机尺寸验收，已按调整后的范围完成全部 32 项；集成、回归、性能和手机视口结果记录在下文。iOS／Android 实机、相机硬件与 PWA 系统跳转未验证，不属于本次交付门槛。

## 设备与连接

目标电脑必须运行 Carrel 并开启设备访问，连接通过局域网或用户自己的隧道直接到达目标，不经过另一台 Carrel 或 Carrel 托管中继。关闭目标窗口会关闭访问服务；herdr-core 是否仍保留 Agent 进程与设备是否在线分别判断。访问端关闭视图只应分离连接，停止进程需要单独操作。

配对是单向授权：电脑 A 获准访问 B，不代表 B 获准访问 A；手机与 A 配对也不等于获准访问 B。目标保留“可操作”和“仅查看”角色。未知角色按只读处理，不能因为升级或配置异常获得写权限。撤权后已有连接关闭；降权后释放终端尺寸控制，已经排队但尚未执行的输入和启动也会在执行前再次检查权限。

桌面使用目标的配对链接。保存记录将设备完整公钥身份与访问地址分开，更新地址必须验证同一公钥；同地址出现不同身份会拒绝自动替换。移除本机保存的连接不撤销目标授权；要撤销，应在目标的已配对客户端列表操作。为恢复误移除的连接，客户端身份文件保留。

桌面设置入口为“设备访问”，原“手机访问”开关现为“允许设备访问”，配置仍使用原 `Phone` 字段。访问端从侧栏“添加设备”或设置里的“已保存设备”粘贴目标配对链接；目标端开启访问后提供二维码及链接。保存其他设备无需开启本机服务。设置搜索仍支持“手机访问”、Phone 和 remote。

手机顶部设备选择器导航至各目标自己的页面，“+”入口可以扫码、导入二维码图片或粘贴配对链接。相机需要 HTTPS 和浏览器许可；局域网 HTTP 可以导入图片或粘贴链接。目录只携带地址、名称、公钥和最近访问时间；最多 32 条，整个导航 fragment 不超过 16 KiB。各来源保留各自私钥；改变域名、协议或端口时可能需要重新配对，不保证任意新地址免授权。不同设备有独立入口，不需要原入口电脑一直在线。

## 配置与迁移

连接数据在统一数据目录的 `connections/` 内，独立于目标服务的 `phone/`：

- `connections.json`：版本、名称、规范化地址、目标公钥及客户端密钥引用；没有配对码或客户端私钥。
- `keys/<完整目标指纹>.key`：每个目标独立的客户端身份；Windows 使用当前用户 DPAPI，其他平台使用 0600 文件与 0700 目录。

配置或身份文件损坏时返回错误并保留原文件，不以自动生成新身份覆盖它。打开尚未使用设备连接的空数据目录不会创建文件。统一数据目录迁移会复制 `connections/`，同一系统用户迁移后身份和配对保持有效；Windows 换机器或系统用户不保证可解密，需显式重新配对。

服务端原来的 `phone/` 密钥、授权列表和 push 配置保持原位置，原 `Phone` 配置兼容。新增连接文件独立存放，旧版本写回 workspace 不会删除它们。

## 协议兼容

握手继续使用 `carrel-phone/1` 和版本 1。客户端可在 `hello.capabilities` 请求扩展，目标只回传双方支持且已实现的能力；没有请求扩展的旧手机不收到新的身份字段。能力不是权限，每次写操作仍检查当前授权。

`identity/1` 提供完整公钥摘要 `hostId`、完整公钥 `serverKey` 和每次服务启动变化的 `serverEpoch`。设备身份在重开及数据目录迁移后不变，服务运行期会变化，后续控制操作据此拒绝旧运行期请求。

当前协商包括 `views/1`、`messages/1`、`chat-stream/1`、`questions/1`、`terminal-stream/1`、`terminal-size/1`、`directory/1`、`history/1` 和 `operations/1`，只有目标对应接口可用时才声明。新客户端读取旧握手时以未声明能力处理。

## 目录与历史

目录按设备身份区分项目、工作树和会话。默认每页 100 条，上限 500 条；分页携带修订号，期间目录变化时要求重新读取，避免混合两份快照。增量包含更新、删除和明确的会话绑定映射；增量记录有界，落后过多时回到分页快照。每次重连先读取完整目录，旧手机继续使用原 board 格式。

会话记录 ID、终端 ID、CLI 的外部会话 ID 和 core 地址分开使用。尚未发现对话记录的终端先以临时记录列出；绑定到实际对话后，目录提供旧记录、新记录与共同 runID 的映射。恢复后的会话记录不变，运行实例使用新的 runID；仅重新附加同一终端视图不会改变它。

运行中、启动中、已停止及后端状态未知分别显示；访问端离线不能证明目标进程已经结束。停止或关闭标签后的未绑定终端保留记录和最后快照，Shell 可重新启动；这些新记录以 `origin: terminal` 保存。回退旧版本会按旧迁移规则忽略普通 Shell 记录，因此回退前应备份 workspace 与 history。

目录不读取对话正文。打开结构化历史时，目标使用既有 Agent 解析器读取有界尾部；停止的会话无需出现在 `a.live` 中，消息明确标为快照。记录删除或文件不可读返回不可用，不生成聊天内容。herdr-core 提供真实终端流；本地终端提供文本预览。停止记录的终端快照独立读取，最大 4 MiB，超过上限明确报错。

## 验证记录

### 操作回执基础设施

生命周期协议为每个授权身份保存运行期内的操作序号高水位，所有客户端合计最多保留 256 条详细回执，执行中记录不淘汰。相同序号和摘要返回原结果，不重复执行；同序号内容不同拒绝。回执淘汰后旧序号返回未知，目标重启后旧运行期请求失效。重连只查询回执及目录，不自动补发新建、停止或恢复。

回执区分已接受、执行中、成功、失败和结果未知。调用端断线不撤销已接受动作，执行前仍检查目标上的当前权限。桌面及手机均提供新建、停止、恢复／重新启动按钮和待核对结果。

新建只接受目标已有项目、工作树及可启动 Agent／Shell，参数不接受任意命令或客户端路径。路径校验与命令准备在后台完成，回到主线程再核对项目和工作树。分配终端不代表启动成功：本地 PTY 等待进程观察，core 核对进程状态，并在首次就绪后观察一秒启动期，捕获 CLI 立即拒绝参数等情况。这增加约一秒的后台确认延迟，不阻塞窗口；它证明已观察到启动，不保证程序以后不会失败，后续退出继续体现在目录中。

“恢复”使用已有外部对话 ID 和当前目标 Agent 的恢复参数；无 ID 时显示“重新启动”，复用原命令及目录。保存了 Shell 命令的记录不会因之后修改默认 Shell 而改用新命令。原目录、CLI 或会话记录失效时返回失败，不回退到项目主目录或新对话。同一稳定会话的恢复串行化，本机恢复菜单也使用相同的进程启动函数；远端恢复不改目标当前选中项目和会话。

“停止”成功表示已确认原实例退出，历史保留；“结果未知”表示请求可能已经发生，但退出或回执无法确认。未知不能当作失败后重试。Windows 本地 PTY 关闭后仍通过已核实创建时间的进程句柄等待退出；观察超时回执未知，并继续观察原进程的退出以修正目录，不重发停止。core 读取终止结果，并等受父生命周期约束的子会话及最终输出结束；后端断开不报成功。

2026-11-29 通过相关包竞态测试与受控 Shell 验证：已有工作树新建、启动数量上限、CLI 缺失、异步后端启动失败、CLI 拒绝恢复、并发恢复只有一个实例、旧 runID stop 被拒绝、退出后快照保留、超时后目录由未知转为停止，以及排队时降权不执行。没有运行真实 Agent 任务。断连测试还暴露并修复了 hc 客户端关闭时遍历流映射与流删除之间的竞态，新增 20 轮、每轮 128 个读流的回归测试。

### Go 访问客户端

原生客户端沿用同一 Noise IK 和加密分片协议。每个活动目标独占连接，20 秒心跳、60 秒读取超时；临时网络错误采用带抖动的指数退避（1–30 秒），身份变化、撤权、未配对及协议拒绝停止自动尝试。地址跳转不会自动跟随。旧目标继续提供原协议能力，未协商的新增请求会在访问端拒绝。

每次连接状态变化更新 generation；交给主线程的回调执行前仍要核对，防止旧设备或旧连接的消息覆盖当前视图。发送捕获具体连接，断开后不排队、不重放。接收队列同时限制 32 条和 8 MiB，单条重组最大 8 MiB；消费过慢使旧连接失效并清除排队内容。窗口退出取消握手、读取、心跳及退避等待。

`go test -race ./internal/remote -run '^TestClient' -count=1` 验证配对、分片、并发写入、原授权重连、旧事件／输入失效、身份变化、撤权、未配对、队列边界、旧服务端响应及地址重定向拒绝。

### 原生设备导航

桌面侧栏现在提供本机／已保存设备选择器和添加入口；粘贴目标配对链接，验证公钥与授权成功后保存。编辑设备可提交新地址或同一公钥的配对链接，验证失败保留原地址。移除只删除本机保存的入口，目标授权不变；设置的手机页也列出保存设备，无需开启本机访问服务。

远端目录与本机 workspace 分开，保留每设备的项目、工作树、会话选择、折叠状态及列表位置。分页按同一修订号收齐后显示；2 秒查询活动目标增量，断线后重新取得快照。旧目标保留原运行中列表。支持结构化对话的会话可切换 Chat／Terminal；Shell 直接显示终端。

切换关闭旧连接，旧回调在主线程再次核对目标和连接 generation；关闭窗口等待设备工作线程退出。未选中的设备不轮询，远端视图不显示本机文件／Git 操作，也不响应本机新建／关闭终端等快捷键。离线保留上次目录，单独标注可达状态，不把连接中断当成会话停止。

2026-11-29 显式加载 `ghostty-vt.dll`：`go test -race -tags=mygo_nowebview ./internal/desktop -run '^TestDevice' -count=1` 通过。覆盖两目标同 ID 隔离、1000 条分页、过期配对码、错误公钥、更新地址、重开配置、移除、撤权、旧目录及回调取消；`ui.NewTester` 检查亮暗主题与 640×480、1100×720 布局。手机、Chat、工作树、侧栏和数据目录相关回归通过；截图位于 `artifacts/device-navigation/`。这不替代两台实机和手机浏览器验收。

### 原生远端 Chat

Chat 通过远端内容事件呈现正文，不在访问端读取目标的磁盘路径。每个设备及会话独立保存草稿；离开会话取消订阅并释放正文缓存，迟到事件必须匹配连接 generation 和订阅 token。停止后的正文明确显示为历史。远端 Markdown 的链接及图片不能进入访问端的文件、Git、编辑器或本地图片加载路径。

消息发送保存 token 与运行期，确认丢失后只查询原回执，不自动补发；未知状态要求核对结果，发送成功只清除仍等于原消息的草稿。新协议的输入必须携带运行实例，不能省略 runID 回退到旧输入入口。问卷使用本机共用的分步输入执行器，执行前及每段按键前校验问题状态、进程身份和当前权限；旧答案、排队期间撤权及运行实例变化不会写入新进程。

2026-11-29 执行 `go test -race -tags=mygo_nowebview ./internal/remote ./internal/desktop -run 'Test(DeviceChat|PhoneQuestion|ChatQuestion|Message|ModernMessage)' -count=1` 通过；设置 `CARREL_DEVICE_SHOTS` 实际渲染并检查亮暗主题。测试覆盖跨设备同 ID、草稿、断连回执核对、不重复发送、历史标记、问卷翻页、重新打开后迟到答案回包、只读及撤权。此记录只证明这些场景，不替代完整生命周期或手机验收。

### 手机设备目录与切换

旧 `carrel.server` 映射为当前来源的设备条目，迁移不读取或复制 `carrel.device` 私钥。设备目录导入只保存导航元数据，不建立授权，不执行会话动作；首次目标仍须独立配对。冲突公钥、格式错误、超过 32 条或 fragment 超过 16 KiB 均拒绝整次更新，保留原记录。导入目录不会替换已保存的设备地址和名称，存储失败会显示错误。

离开页面时关闭连接并取消旧订阅；回到浏览器缓存页面先重新连接，过期连接回调按 generation 拒绝。顶部“保存设备入口”提供复制／分享独立地址，只含当前设备的公开密钥，不含一次性配对码或其他设备目录；新浏览器仍须配对。非安全来源无法调用剪贴板时可手动选中复制。

2026-11-29 通过 ego-browser 的两个独立来源测试服务验证 A→B→A、返回后免重复配对、A 关闭后独立打开 B、离线导航失败后返回 B，以及会话页返回／前进与刷新；检查 390×844 保存入口弹窗。草稿按来源、完整目标公钥和会话 ID 持久保存，两个来源使用相同会话 ID 也不互相覆盖。保存消息回执 token 后才发送，刷新只查询原 token；模拟写入后延迟回包并立即刷新，目标仅记录一次输入（A=1，B=0）。隐藏页面取消正文／终端订阅及回执轮询，重新可见时重新打开视图，不缓存按键。

`TestPhoneViewState` 覆盖草稿／视图刷新恢复、同 ID 设备隔离、不同会话的多标签写入、未知回执、损坏存储、容量及存储失败时不发送。单设备最多保存 256 份非空草稿，达到边界明确报错，不驱逐未发送内容。测试均使用临时授权和模拟会话源，结束后关闭浏览器任务空间及服务，不替代完整桌面实例或手机实机验收。生命周期待查回执、通知及资源验收的后续结果见下文。

二维码解码采用固定的 [jsQR 1.4.0](https://github.com/cozmo/jsQR)，从 `webdeps` 构建为按需加载的 `qr.js`（131199 字节），随附 Apache-2.0 许可证（11358 字节）。相机最多每 250 ms 解码一帧，画面长边最多 720 像素；图片最大 10 MiB，解码长边最多 1280 像素。识别结果先填入配对链接，用户点击连接才导航。取消、隐藏页面或切换设备会释放相机，异步返回也核对操作 generation。

`TestPhoneDeviceDirectory` 覆盖条目数、传递大小、URL 校验、完整公钥冲突、迁移与来源隔离、目录不含私钥及其他目标配对码；`TestPhoneDeviceQR` 使用真实生成的二维码像素验证正常／反色解码、错误内容、图片导入、模拟视频帧、不可用相机、超限图片及取消清理。原 `TestPage`、错误／过期配对码回归通过；`go test -race ./internal/remote -count=1` 和 `npm ci; npm run build` 通过。相机权限交互和 iOS／Android 实机效果尚未验证。

### 停止范围

2026-11-29 核对已安装 `hc 0.1.22` 的 `hc schema`：`terminal.kill` 只有必选 `terminal` 与可选 `caller` 参数，返回观察到的终端结果。它没有预期进程实例或子会话清单条件。项目的 `docs/subagents.md` 及受控测试确认父进程结束会按 core 规则级联结束子进程（包括 `--outlive-parent` 例外）。

2026-11-29 用户确认调整为执行时范围：停止父会话时，包含执行时受本机父子停止规则影响的全部子会话，含确认后新增者；`--outlive-parent` 例外仍沿用本机规则。预览返回父 runID、当前子会话及例外标记；清单不作为范围上限。父会话运行实例仍须校验，旧 stop 不能终止恢复后的新进程。真实 core Shell 测试在预览后创建两个子会话，普通子会话被停止，outlive-parent 子会话保持运行；新的预览也正确标出该例外。不需要修改 core 接口。桌面与手机确认框均已接入。

### 桌面生命周期入口

远端项目／工作树页可选择目标配置中的 Agent 或 Shell 新建会话；会话页根据目录状态提供停止、恢复或重新启动。停止确认显示目标设备、会话及当前子会话，明确新增子会话也受停止规则约束，独立生命周期的子会话标注“继续运行”。关闭远端视图只取消订阅。

提交前将待核对操作写入统一数据目录的 `connections/<完整目标摘要>.operation.json`，保存成功才发送；每个目标同时保留一条未核对操作，须查看结果后才可继续发起。重连及重开从目标查询高水位和原回执，不重发新建／停止／恢复。断线、仅查看、旧目标缺少能力时禁用操作；目标重启或回执缺失显示结果未知。成功后可从结果打开对应会话，不改变目标电脑选中视图。

本机标签、会话菜单和看板停止入口共用实际退出观察逻辑，停止失败保留当前记录；关闭标签和停止后查看历史保留各自导航行为，异步结束不会抢回用户已经切换的视图。本机恢复仍共用命令准备及稳定会话绑定。

2026-11-29：`TestLocalStopMenuWaitsAndKeepsNavigation` 在本地 PTY 与 core 受控 Shell 下通过；`TestTerminalLifecycleAndHistory`、`TestRemoteStop*` 回归通过。`TestDeviceOperationsNativeControlsAndPending` 与 `TestDeviceOperationReopenAndEpochMismatch` 使用 `ui.NewTester` 验证新建、停止预览及例外、重新启动、只读禁用、重复点击、切换设备后已接受动作继续完成、重连及重开只查回执。`TestPendingOperationSurvivesReopenAndRejectsDamage` 验证持久化及损坏文件拒绝；均运行竞态检查。

### 原生终端与手机生命周期验收

原生远端终端由 MyGo 解析真实输出；一个不向目标回写的解析器生成 Mirror 帧，显示端只发送用户键盘、IME 提交、粘贴和鼠标输入。解析器的 DSR／DA／颜色／剪贴板查询不回发，输出不能改写访问端剪贴板。运行流携带 runID 和订阅 token；停止历史使用单独快照。旧目标没有 token，重新打开流时重建连接隔离迟到输出；缺少历史能力时显示不可用，不尝试订阅已停止进程。

2026-11-29，显式加载 `dist/windows-amd64/ghostty-vt.dll` 并设置 `CARREL_TEST_HC=1`：原生终端自动回复抑制、中文 IME、bracketed paste、SGR 鼠标、尺寸先于输入、仅查看、迟到流拒绝及 detach 后 core Shell 继续运行均通过竞态测试。使用 `ui.NewTester` 和真实 Windows core PTY；此项没有宣称完成可见原生窗口的手工验收。

手机项目页按 checkout 显示新建入口、父子会话和历史。停止确认说明执行时全部受控子会话，独立子会话标注继续运行。待核对操作先写当前来源及目标身份下的存储，再发送；刷新及返回只查回执。已停止会话可读 Chat／终端快照，可恢复或重新启动。仅查看、离线、缺少能力和已有未核对操作时禁用动作。

ego-browser 使用两个独立来源的临时 fixture 验证新建后立即刷新、停止后立即刷新、历史、重启、只读禁用、A→B→A 草稿隔离和错误设备通知拒绝。第二轮记录 A 的 stop／restart 各 1 次、B 操作 0 次、两端输入均 0，刷新及页面生命周期事件没有重放。页面 `pagehide/pageshow` 和隐藏恢复通过合成浏览器事件验证，不等同于 iOS 后台回收；截图 `C:/Users/gaoguangxing/ego/carrel-phone-lifecycle-20261129/final-mobile.png` 为 390×844 Chromium 模拟。测试任务空间与服务已关闭。

### 通知与手机入口边界

通知携带目标完整身份、运行期、稳定会话 ID 和 runID，标题显示目标名。Service Worker 只寻找自身来源的页面；当前只有 B 页面时，A 通知打开 A 来源，不向 B 发送答案。页面再次核对设备、运行期、当前 runID 和可操作权限；目标在主线程重新读取当前问题、校验指纹和选项后才输入。旧格式通知可以导航，缺失现代身份字段时不自动作答。

`TestPhoneNotificationRouting` 验证 Service Worker 的跨来源路由及页面校验，`TestPushAlerts` 验证加密通知中的归属，`TestPhoneNotificationAnswerRechecksRunAndQuestion` 和执行前降权测试验证旧进程、旧问题、非法选项及撤权不会输入。未测试实际推送服务和手机操作系统通知交互。跨来源地址变更需要重新配对；PWA 跳到另一设备可能交给系统浏览器，首版不提供跨站统一离线入口或后台汇总通知。

### 资源回收

手机 Chat 持续限制为最近 300 条／2 MiB；终端待渲染队列最多 256 项／4 MiB，超限取消订阅并提供重试，隐藏／关闭清空排队输出。旧 xterm 写入完成回调须匹配渲染 generation，不能驱动新订阅。原生每个活动终端的解析与显示端各限制 2 MiB scrollback、8 MiB 图像缓存，镜像帧最大 8 MiB，输入队列最多 32 条、每条 64 KiB。

`TestDeviceResourcesAcross100Switches` 在 8 台保存设备、每台 1000 条停止历史和 1 条运行会话下通过竞态检查。每次只有当前设备 1 个连接、1 个正文流及 1 个尺寸租约，离开全部回到 0；没有为其他设备打开正文。停止所有访问端 worker 后，0／50／100 次切换采样分别为 15／15／15 goroutine、43894／44096／44187 个堆对象、23371376／21697296／21617544 字节 Go heap。该样本未出现随切换次数线性增长，数字包含测试宿主与 UI 框架，不代表发布版工作集。

`TestSlowContentViewerDoesNotBlockOtherClients` 冻结一个输出消费者，填满其 32 项队列并验证背压；另一真实加密连接完成 10 次输入／ping，本机输入继续，取消后阻塞生产者退出。客户端队列边界、隐藏页面、迟到订阅、内容裁剪和有序尺寸测试同时通过。

### 已执行检查

2026-11-29，Windows amd64，Go 1.27.3：

- 协议测试覆盖旧手机格式、协商交集、未知能力、停止／重新开启和重新创建服务后身份不变及运行期更新；既有 Node 手机客户端完成配对、看板和重新连接回归。
- 连接配置测试覆盖地址规范化、错误公钥、同地址换身份、损坏文件保留、密钥路径限制、Windows 私钥保护，以及真实数据迁移后使用原客户端身份重新握手。
- 权限测试覆盖排队的按键、粘贴、审批和启动在降权／撤权后不执行；未知角色不能写入，降权后尺寸租约被释放。
- 目录测试覆盖 1000 条元数据分页、增量淘汰、绑定映射、同 ID 多主机、恢复更换运行实例、项目移除及停止 Shell 快照。显式加载 `dist/windows-amd64/ghostty-vt.dll` 后运行原生目录和权限测试，确认没有跳过；手机、发现绑定、重复记录和终端历史回归通过。

原生界面、完整生命周期及跨端操作的集成证据如下；最后一项的验收方式与结果见“ego 手机尺寸最终验收”。

### 最终回归（2026-11-29）

Windows amd64、Go 1.27.3、MyGo v0.10.0、hc 0.1.22。设置 `MYGO_GHOSTTY_VT` 为 `artifacts/cross-device-validation/ghostty-vt.dll` 的绝对路径、`CARREL_TEST_HC=1` 后执行：

```powershell
go test -tags=mygo_nowebview ./... -count=1 -v -timeout 12m
go test -race -tags=mygo_nowebview ./internal/desktop -run '^Test(Device|Remote|Phone|LocalStop|Core|DataDirectory|NativeOrdinary|TerminalKeeps)' -count=1 -v -timeout 12m
go test -race -tags=mygo_nowebview ./internal/remote ./internal/hc ./internal/datadir -count=1
go test -race ./internal/agentproc -count=1 -v
go vet -tags=mygo_nowebview ./...
```

以上均通过。全仓测试的 desktop 包用时 495.122 秒，包含本机 Chat／问卷的真实 PTY、工作树导航与生命周期、子会话及数据目录回归；相关 desktop 竞态检查用时 446.775 秒。原始日志分别为 `artifacts/cross-device-validation/all-tests-verified.txt`、`race-desktop-final.txt`、`race-services.txt`、`race-agentproc.txt` 和 `vet-verified.txt`（vet 成功无输出）。较早的 `all-tests-final.txt` 记录过一次提交文案测试失败，不能作为最终结果：测试曾在 Git 刷新期间点击禁用按钮，现已等待按钮可用，单独连续两轮与最终全仓均通过。

全仓中的可选浏览器 fixture 与性能采样默认跳过，已分别按下文的独立流程执行；实装 Agent、外部隧道及本地用量 profile 等可选测试没有启用。本次没有运行真实 Agent 任务。最终全仓的 100 次设备切换采样在 0／50／100 次分别为 18／18／18 goroutine，堆对象 47667／47665／47015，Go heap 24465224／22717320／22417608 字节。

Windows 构建可复现为 `go build -tags=mygo_nowebview -o artifacts/cross-device-validation/Carrel-verified.exe .`，并将匹配的 `ghostty-vt.dll` 放在可执行文件旁。已验证构建为 40575488 字节，SHA-256 `09fad3247a1797191d6b11e3b4e1b2ec7537f684db9957b1297bed6037629dbe`；其后的改动仅涉及测试与验收文档。真实窗口 smoke 证据见下一节。`git diff --check` 与 `openspec validate cross-device-sessions --strict` 通过；三份规格的场景映射见下文，7.2 按用户确认改为 ego 手机尺寸验收并已完成。

### 独立 App/core 集成验收

`TestDeviceCoreLifecycleEndToEnd` 使用独立数据目录的访问端 App 和目标 App，以 `ui.NewTester` 驱动原生视图，真实 core Shell 完成新建、输入回显、停止、历史、重新启动、目标 `shutdown`、从原目录重新建立 App、重新连接和撤权。重开不是简单切换监听开关；复用原配对，稳定会话记录没有重复，目标原选中视图没有被远程动作抢走。原生可见窗口／PTY 的另一次 Windows smoke 和此测试互补，后者自身不创建可见窗口。

2026-11-29，`TestDeviceCorePhoneBrowserFixture` 启动两个独立数据目录的真实 App/core，ego-browser 在 390×844 Chromium 中完成：Alpha 新建一个 Shell、`echo CORE_PHONE_OK` 双回显、确认停止后查看保留历史、重新启动原记录且 runID 改变、`echo RESTART_INPUT_OK` 双回显、添加 Beta 并 A→B→A；关闭 Alpha App 后独立访问 Beta，再从原目录重开 Alpha，原配对恢复且仍只有一个会话；降为仅查看时操作按钮禁用、输入区隐藏，撤权后显示已移除。App 重开后的 serverEpoch 与 runID 重新协商，不以进程显示状态代替连接身份校验。测试只运行受控 Shell，结束后两个 App、测试 core 子进程和浏览器任务空间均已清理。

浏览器记录在 `C:/Users/gaoguangxing/ego/carrel-core-phone-20261129/`，fixture 状态在 `C:/Users/gaoguangxing/AppData/Local/Temp/carrel-core-phone-20261129/state.json`。验收发现详情页离线时只有状态点变化，已补上明确的“无法连接 Carrel”，并为生命周期禁用按钮增加视觉状态；`TestPhoneStatusPresentation` 覆盖保留内容时的离线文案。实测的两 App 在同一 Windows 主机，不能代替两台物理设备或不同系统的网络验收。

Windows 本机连续启动 PTY 的回归还发现，异步进程启动顺序可能与标签顺序不同。现在本地进程通过专属 `CARREL_TERMINAL_ID` 环境标记绑定，避免停止一个标签却观察另一个进程的退出；只查询当前进程的直属子进程、后台读取、每个环境块最多 1 MiB、绑定后沿用原监控，不增加常驻扫描。读取失败时不猜测身份。`TestChildEnvironmentIdentity` 对 64 位与 WOW64 子进程验证 Unicode、大小写和缺失值；本机关闭测试连续五轮竞态检查通过。

当前 Windows 构建 `artifacts/cross-device-validation/Carrel-verified.exe` 再次在仓库外的独立临时目录执行 `--smoke`，结果为 nativeWindow、visible、ptyRoundTrip、chatAnchorsAndTerminal、agentActivity、updatesWhileMinimized 全部 true，webview false，进程退出码 0，窗口自动关闭。截图及 JSON 在 `C:/Users/gaoguangxing/AppData/Local/Temp/carrel-native-final-20261129/result/`；已查看截图确认渲染。该轮与回归测试并行，不作为性能对照样本。构建目录同时包含 `ghostty-vt.dll`，直接运行无需另设终端库路径。

### 规格场景与证据对应

| 规格 | 覆盖场景 | 主要证据 |
|---|---|---|
| device-connections | 单向授权、保存／重开／迁移、更新地址、身份冲突、损坏文件 | `TestConnections*`、`TestDeviceAddressUpdateRemoveAndReopen`、`TestPairingLinkAndEndpointValidation` |
| device-connections | 加密与旧协议兼容、关窗重开、撤权及排队中降权 | `TestPage`、`TestProtocol*`、`TestClient*`、`TestQueuedOperationsCheckCurrentPermission`、`TestPhoneExecutionChecksPermissionOnUIThread`、真实 App/core 验收 |
| device-session-navigation | 原生导航、本机状态恢复、同 ID 隔离、权限／离线、迟到回包、草稿／回执 | `TestDeviceNativeNavigationIsolation`、`TestDeviceOfflinePermissionAndNativeLayout`、`TestDeviceChat*`、`TestDeviceOperation*` |
| device-session-navigation | 手机添加、来源隔离、返回前进、独立入口、通知归属 | `TestPhoneDeviceDirectory`、`TestPhoneDeviceQR`、`TestPhoneViewState`、`TestPhoneNotificationRouting`、ego-browser 两来源及真实 App/core 验收；7.2 已完成 ego 手机尺寸验收，实机相机权限、系统 IME、PWA 跳转不在本次验收范围 |
| remote-session-access | 目录／父子／历史、无正文扫描、真实终端／预览、过期问卷及输入、尺寸交接 | `TestDirectory*`、`TestPhoneDirectory*`、`TestPhoneStoppedShellHistoryAndMissingRecord`、`TestPhoneQuestionRunAndQueuedRevocation`、`TestPhoneSize*`、`TestBoundTerminalStreamRejectsStaleRequests`、`TestDeviceTerminal*` |
| remote-session-access | 新建限制与失败、停止实际退出／新增子会话、恢复语义／并发、未知回执、旧 run 拒绝 | `TestRemote*`（`session_operations_test.go`）、`TestOperation*`、`TestDeviceCoreLifecycleEndToEnd`、ego-browser 真实 Shell 验收 |
| 两份会话规格的资源约束 | 按需订阅、慢端隔离、100 次切换、队列边界、性能预算 | `TestDeviceResourcesAcross100Switches`、`TestSlowContentViewerDoesNotBlockOtherClients`、`TestPhoneNoiseLimits`、五轮交错 benchmark |

### ego 手机尺寸最终验收

2026-11-29 用户明确要求“最后一项使用 ego 调整到手机尺寸进行验收即可”，据此更新 design 与任务 7.2。实际环境为 Windows 上 ego lite 0.6.3.17／Chromium 156、普通浏览器页、loopback 两个不同端口来源，使用独立数据目录的真实 App/core 与受控 Shell。开启 mobile viewport 与触摸模拟，未伪称 iOS Safari 或 Android Chrome 实机。

| 项目 | 本轮结果 |
|---|---|
| 手机布局 | 320×740、390×844、430×932、844×390 横屏及 390×480 键盘高度均无页面横向溢出；截图已查看，终端、返回／停止与底部键盘按钮可见。快捷键栏允许横向滚动。 |
| 添加与切换 | 非法链接显示错误，合法 Beta 链接完成独立配对；Alpha→Beta→Alpha 免重复配对，浏览器返回／前进恢复对应设备。 |
| 输入 | 英文回显、CDP 中文组合输入与提交、浏览器 ClipboardEvent 粘贴均得到真实 Shell 双回显。ego 两次读取 Windows 剪贴板失败后，改用页面粘贴事件验证应用处理；未宣称系统剪贴板链路通过。 |
| 键盘高度 | 390×844 缩至 390×480 后继续输入 `echo KEYBOARD_HEIGHT_OK` 并收到回显，光标与输入区可见，再恢复高度。该方式模拟视口变化，未调用手机软键盘。 |
| 离线与独立入口 | 关闭 Alpha 后详情保留内容，明确显示“无法连接 Carrel”，停止及按键禁用；保存的 Beta 入口仍可独立连接。 |
| 重开与权限 | 重开 Alpha 后原配对与会话视图恢复；降为仅查看后停止禁用、输入栏隐藏。Alpha 最终仅一个会话、Beta 零会话，无切换导致的重复创建。仅查看沿用目标宽网格并缩放显示，文字较小，可用字号按钮调整。 |

脚本、截图及 `viewport-results.json`／`final-results.json` 保存在 `C:/Users/gaoguangxing/ego/carrel-mobile-final-20261129/`。输入与键盘最终截图为 `keyboard-active-final.png`，离线为 `offline-final.png`，仅查看为 `watch-final.png`。本轮未修改产品代码；新建、停止、恢复、二维码导入与草稿隔离的其他验收见此前记录。相机硬件、移动系统 IME、移动后台回收、实际推送和 PWA 系统跳转仍未测试，按用户调整不作为本次完成门槛。

ego TaskSpace 69 已关闭全部测试页面；fixture 收到 stop-all 后退出并清理受控 Shell，`TestDeviceCorePhoneBrowserFixture` 通过（441.708 秒），日志在 `artifacts/cross-device-validation/mobile-final-fixture.txt`。

### 性能基线

在修改 desktop 会话目录／视图前执行：

```powershell
go test -tags=mygo_nowebview ./internal/desktop -run '^$' -bench 'BenchmarkNativeWorkspace1000Sessions|BenchmarkSyncPhone' -benchtime=1s -count=5
```

样本机器：Windows，Intel Core i7-1165G7，8 个逻辑线程。1000 会话原生重绘五次为 356572、388838、669456、394792、395295 ns/op，中位数 394792 ns/op（约 0.395 ms），177 allocs/op。`BenchmarkSyncPhone` 五次为 221579、239015、288914、451854、439621 ns/op，中位数 288914 ns/op（约 0.289 ms），313–315 allocs/op。

采样期间有其他编译工作，波动较大；这些是初始基线记录，不是性能提升结论。最终应在同机、同构建模式和无并发编译条件下重复基线与修改后样本，核对设计中的 10% 回退预算；同时记录 CPU、堆、Windows 工作集、网络 RTT 和外部隧道进程开销。

2026-11-29 最终对照：以 `55c424b62a1cfff77034e1940fc004be3c5c773a` 的独立只读 checkout 为 baseline，预先编译两个 `-tags=mygo_nowebview` 测试程序后串行执行，采样时没有并发编译或其他 Carrel 测试。五轮交替 baseline→current / current→baseline，每个基准 `-benchtime=3s -count=1`；日志为 `artifacts/cross-device-validation/paired-<1..5>-<baseline|current>.txt`。未删去异常值。

| 基准 | baseline 五轮 ns/op | current 五轮 ns/op | 中位数变化 |
|---|---|---|---|
| 1000 会话原生重绘 | 393504, 552989, 370523, 708713, 394913 | 420580, 722491, 408444, 415721, 391608 | 394913 → 415721，+5.27% |
| SyncPhone | 339516, 355645, 255036, 245328, 449528 | 282362, 277590, 351305, 248107, 342834 | 339516 → 282362，−16.83% |

两项中位数均在 10% 回退预算内；样本波动明显，不能据此承诺所有设备都会提速。原生分配为 177→179 allocs/op，SyncPhone 为 312→312。初次 current 原生五轮中位数为 580028 ns/op（baseline 393607，超预算）；CPU profile 显示主要时间在 UI 布局／绘制。未保存任何目标时改为轻量本机标签与添加按钮，已有目标仍使用设备下拉选择器。以上结果是该改动后的完整交错样本。

`TestDeviceNativePerformance` 在相同 Windows 环境以非 race 构建运行，单个测试进程同时包含目标、访问端、1000 条目录及真实 MyGo 终端，回显来自受控 loopback host：25 次输入丢弃前 5 次预热后，中位显示延迟 35.2364 ms，P95 38.2576 ms；0.893 秒采样期间进程 CPU 0.422 秒，Go heap 14433928 字节，Windows 工作集 63836160 字节，24 goroutine。加密 WebSocket 的单条目录请求／应答中位 571.4 µs、P95 1.5791 ms，包含序列化及目标处理，不能当作纯网络 RTT。此测试没有外部 CLI 或隧道进程，隧道开销记为未测，亦不能代替用户局域网、移动网络输入延迟。可见窗口原生 PTY 的单独 smoke 记录在 `artifacts/cross-device-validation/native/`，进程口径与这里不同。

复现性能样本前，先 `go test -c -tags=mygo_nowebview ./internal/desktop -o <test.exe>`，随后直接运行测试程序的 `'-test.run=^$' '-test.bench=BenchmarkNativeWorkspace1000Sessions|BenchmarkSyncPhone' '-test.benchtime=3s' '-test.count=1'`。延迟采样设置 `MYGO_GHOSTTY_VT` 为 DLL 的绝对路径、`CARREL_DEVICE_PERF=1` 后运行 `go test -tags=mygo_nowebview ./internal/desktop -run '^TestDeviceNativePerformance$' -count=1 -v`，原始结果为 `artifacts/cross-device-validation/input-performance-final.txt`。
