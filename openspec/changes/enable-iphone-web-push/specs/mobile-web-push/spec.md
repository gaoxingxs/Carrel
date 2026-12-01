# Spec Delta

## Purpose

让已配对的手机通过系统 Web Push 接收所属电脑的会话关注事件，在网页退到后台或手机锁屏时仍可获知变化。明确安装授权、订阅状态、按设备免打扰、失败恢复及资源边界，保证用户不会把订阅成功或推送服务接收误认为手机已经展示通知。

## ADDED Requirements

### Requirement: Explain notification readiness

手机 SHALL 按实际能力呈现通知入口及就绪状态，区分非可信 HTTPS、需要从主屏幕打开、不支持 Web Push、系统权限拒绝、服务未连接及初始化失败。在受支持的 iPhone 上 SHALL 提供添加到主屏幕并从图标打开的引导；不满足条件时不得显示通知已启用。

#### Scenario: Open through plain HTTP
- **WHEN** 手机从局域网 HTTP 地址打开页面并查看通知入口
- **THEN** 页面提示通知需要可信 HTTPS，而会话访问仍按原有能力工作

#### Scenario: Open in an iPhone browser tab
- **WHEN** 受支持的 iPhone 从 HTTPS 浏览器标签页打开，尚未从主屏幕应用启动
- **THEN** 页面提供主屏幕安装与打开说明，不把浏览器标签页当成可用的 iPhone 推送环境

#### Scenario: Initialization or platform support fails
- **WHEN** 平台缺少通知能力，或通知初始化失败
- **THEN** 页面说明对应原因并提供适用的恢复入口，不把所有失败都解释为需要添加到主屏幕

### Requirement: Ask for permission through explicit interaction

系统 SHALL 仅在用户主动开启通知时请求系统权限，保持权限请求在直接用户交互允许的上下文内。被拒绝后 SHALL 提供系统设置指引，页面刷新、重连和测试通知不得反复弹出授权；用户离开配对来源后不得自动授予另一来源通知权限。

#### Scenario: Enable from the installed app
- **WHEN** 已配对且通知环境就绪的用户点击开启
- **THEN** 系统在该次直接交互中请求权限，授权后建立订阅并向所属电脑确认保存

#### Scenario: Deny permission and reconnect
- **WHEN** 用户拒绝通知权限，之后刷新页面或重新连接
- **THEN** 页面显示已拒绝及恢复说明，不自动再次请求权限，不显示已开启

### Requirement: Confirm and reconcile subscription state

通知订阅 SHALL 绑定已授权客户端及当前来源，通过既有加密连接保存；服务端持久化成功后才确认开启或关闭。界面 SHALL 核对浏览器权限、当前订阅和服务端记录，区分处理中、已开启、未开启、待核对和失败。重复请求不得产生重复订阅或重复测试推送，迟到回执不得覆盖较新的用户选择。

#### Scenario: Saving fails
- **WHEN** 浏览器已获得订阅，但电脑保存失败
- **THEN** 页面显示失败并允许重试，服务端不把未持久化的订阅作为成功记录发送通知

#### Scenario: Acknowledgement is lost
- **WHEN** 电脑已经保存订阅，但连接在确认到达手机前断开
- **THEN** 页面显示待核对；重连查询并比较实际状态后再显示结果，不盲目重建订阅或重复发送测试通知

#### Scenario: Turn off and receive an old response
- **WHEN** 用户关闭通知后才收到先前开启请求的确认
- **THEN** 旧确认不会恢复开启状态；只有电脑停止订阅且浏览器注销结果已核对后才报告完整关闭，部分失败可继续修复

#### Scenario: Return after a permission or subscription change
- **WHEN** 用户从系统设置撤销权限、浏览器清除了订阅，或电脑已移除过期订阅
- **THEN** 下次打开时显示实际状态并停止使用失效记录，未经用户再次开启不得自动恢复通知

### Requirement: Test notifications report only observable results

已开启通知的用户 SHALL 能主动发送测试通知；测试 SHALL 绕过当前会话免打扰，但不绕过授权或限流。系统 SHALL 分别报告订阅保存状态与最近发送的等待、推送服务已接收、失败或结果未知；不得将服务接收宣称为手机已展示或用户已读。错误信息 SHALL 可理解且不暴露订阅凭据。

#### Scenario: Push service accepts a test
- **WHEN** 推送服务接受测试请求
- **THEN** 页面显示服务已接收，并提示以手机实际通知为准，不报告已送达或已读

#### Scenario: Test fails or becomes ambiguous
- **WHEN** 测试请求被拒绝、超时，或无法确定服务是否接收
- **THEN** 页面保留已确认的订阅状态，分别显示可解释的失败或结果未知，允许用户在限制内主动重试

### Requirement: Deliver attention events independently to each device

系统 SHALL 为既有来源识别出的等待处理、完成、错误和需要关注事件产生手机通知，按设备、会话运行实例及事件去重。对已开启通知的接收设备，SHALL 仅在该设备拥有有效的前台对应会话视图时免打扰。电脑聚焦、共享已读状态、其他设备可见或同设备查看其他会话不得阻止发送；不可识别的 Agent 状态不得伪造为通知。

#### Scenario: Desktop is watching the session
- **WHEN** 电脑正在查看会话 A，而已订阅的手机在后台，会话 A 产生新的完成或等待事件
- **THEN** 手机仍进入通知发送流程，电脑的聚焦和已读标记不吞掉该事件

#### Scenario: One phone views the session and another is locked
- **WHEN** 手机甲正查看会话 A，手机乙已锁屏，两者均开启通知，A 产生关注事件
- **THEN** 仅甲免打扰，乙仍接收推送；甲查看 B 或只停留在列表页时也不抑制 A 的通知

#### Scenario: Visibility becomes stale
- **WHEN** 手机隐藏、离开会话、断线，或前台证明在连接失效后未及时更新
- **THEN** 该视图不再持续屏蔽通知，失效的前台证明最迟在 60 秒内到期

#### Scenario: Duplicate signals and a new question
- **WHEN** 同一事件经状态、铃声或重连重复出现，之后同一运行实例又出现不同的待回答问题
- **THEN** 重复信号被合并，同一个已成功提交的事件不再次发送；新问题可产生新的通知

### Requirement: Keep notification display and actions bound to their target

每条收到的有效推送 SHALL 触发可见系统通知，不以静默推送保活。通知 SHALL 标识所属电脑与会话，并遵守既有来源、身份、权限及运行实例校验；iPhone 首版 SHALL 以点击通知进入页面处理为基本路径，不依赖系统通知动作按钮或锁屏直接执行审批。

#### Scenario: Receive while the app is closed or the phone is locked
- **WHEN** 已安装并授权的 iPhone 在主屏幕应用未打开或锁屏时收到有效推送，且系统设置允许展示
- **THEN** 系统显示通知，处理过程不要求页面或终端流保持连接

#### Scenario: Open an old notification while viewing another computer
- **WHEN** 用户正在查看 B，却点击 A 的通知，且 A 的运行实例或待回答问题已经变化
- **THEN** 打开并验证 A 的页面，展示当前会话或不可用状态；不得向 B 或新的运行实例提交旧答案

### Requirement: Recover from expired subscriptions and revoked access

服务端 SHALL 在订阅过期后停止向该订阅发送，并让客户端在下次连接时了解状态。撤销配对或关闭通知 SHALL 取消尚未发送的任务；每次实际发送前 SHALL 再核对当前订阅与权限。旧发送结果不得删除新订阅或覆盖其诊断，已被推送服务接受的通知不得声称可以撤回。

#### Scenario: Subscription expires
- **WHEN** 推送服务对当前订阅返回 404 或 410
- **THEN** 系统移除失效记录并停止重试，客户端再次连接时可见需要重新开启

#### Scenario: Replace a subscription while a send is in flight
- **WHEN** 旧订阅请求尚未返回，用户已确认使用新订阅，之后旧请求返回过期或失败
- **THEN** 新订阅及其发送状态不受旧结果影响

#### Scenario: Revoke or downgrade before delivery
- **WHEN** 已排队通知的接收设备被撤销或降为仅查看
- **THEN** 撤销后尚未提交的通知被取消；仅查看设备的通知不含可操作按钮，页面也不能执行审批

### Requirement: Support a stable private HTTPS entry

系统 SHALL 支持通过现有自定义地址配置使用固定 Tailscale Serve HTTPS 来源，并提供本地端口、完整域名与手机可达性的设置说明。安装和通知订阅 SHALL 各自绑定来源；改变协议、域名或端口不得复制其他来源的配对私钥或通知权限。该路径 SHALL 不要求公开到互联网或由 Carrel 托管中继。

#### Scenario: Use Tailscale HTTPS
- **WHEN** 用户已配置 Tailscale Serve 转发到 Carrel 的实际本地端口，并在手机访问设置填写其完整 HTTPS 地址
- **THEN** 生成该来源的配对入口，手机在可达该来源时完成配对、主屏幕安装和通知开启
- **AND** 配置说明区分页面访问所需的 Tailscale 连接与通知发送所需的电脑到推送服务网络

#### Scenario: Change the installed origin
- **WHEN** 用户从 HTTP 或另一 HTTPS 来源切换到新的 Tailscale HTTPS 来源
- **THEN** 新来源独立确认配对和通知授权，不宣称原安装、订阅或私钥自动迁移

### Requirement: Bound delivery work and follow application lifetime

通知 SHALL 使用有界发送队列、并发与有限重试，慢推送服务不得阻塞本机交互或其他客户端。通知开启但无事件时 SHALL 不增加手机轮询、后台正文／终端流或常驻 Agent。关闭 Carrel 或关闭远程访问 SHALL 停止新推送并取消未提交任务；已提交给系统的通知可能稍后出现。

#### Scenario: Burst and push service outage
- **WHEN** 大量会话同时产生通知，推送服务缓慢、限流或暂时不可用
- **THEN** 任务数量、发送并发及重试次数维持配置的硬上限，过期或超限任务有明确诊断，本机查看与输入继续可用

#### Scenario: Host closes and reopens
- **WHEN** 用户关闭 Carrel，之后从原数据目录重开并开启远程访问
- **THEN** 关闭期间没有 Carrel 通知后台进程，重开后可使用仍有效的订阅处理新事件，不回放关闭前未发送的队列

#### Scenario: Older client or host
- **WHEN** 手机或电脑缺少新的订阅确认能力
- **THEN** 已有配对、会话访问及可用的旧推送继续兼容；新界面明确标注无法核对的状态，不伪造保存或测试成功
