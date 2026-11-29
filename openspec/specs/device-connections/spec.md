# device-connections Specification

## Purpose

为桌面与手机访问其他 Carrel 电脑提供持久、可撤销的设备连接。明确设备身份、地址、配对授权、连接状态和版本兼容边界，使跨设备会话操作只到达用户选定且已授权的电脑。

## Requirements

### Requirement: Explicit device pairing

系统 SHALL 支持桌面粘贴配对链接和手机扫码添加目标电脑，在验证目标身份并完成目标电脑授权后保存连接。配对 SHALL 只授予当前客户端访问目标电脑的权限，不隐含反向或其他设备的授权。

#### Scenario: Pair and return
- **WHEN** 用户通过有效链接或二维码完成首次配对，之后再次访问同一目标地址
- **THEN** 系统使用已保存身份连接，无需重复配对
- **AND** 界面显示目标电脑名称和当前权限

#### Scenario: Expired or reused code
- **WHEN** 未授权客户端使用过期、错误或已被消费的配对码
- **THEN** 目标拒绝配对并返回可理解的错误，不创建有效连接记录

#### Scenario: Pairing does not propagate authority
- **WHEN** 电脑 A 已获电脑 B 授权，而手机仅与 A 配对
- **THEN** 手机访问 B 仍须获得 B 的独立授权，B 也不会因此自动获得操作 A 的权限

### Requirement: Stable host identity with replaceable addresses

系统 SHALL 分别保存目标身份和连接地址，以完整目标公钥校验重连。修改地址不得静默替换身份；手机浏览器在新来源地址不能取得原身份时 SHALL 明确要求重新配对，不复制其他来源的客户端私钥。

#### Scenario: Desktop address update
- **WHEN** 桌面用户把已配对目标的旧地址更新为新地址，且新地址证明相同目标身份
- **THEN** 系统保持同一设备记录并可复用客户端授权

#### Scenario: Different host at an existing address
- **WHEN** 已保存地址返回不同的目标公钥
- **THEN** 系统停止自动连接并提示身份变化，等待用户明确重新配对

#### Scenario: Mobile origin changes
- **WHEN** 手机改用不同域名、端口或协议访问同一电脑，且该来源没有已授权的浏览器身份
- **THEN** 系统显示需要配对，保留可识别的设备信息且不宣称原授权可直接复用

### Requirement: Encrypted and independently reachable connections

系统 SHALL 使用经目标身份验证的加密通道传输会话数据及控制操作，通过局域网或用户配置的隧道到达目标。访问 B SHALL 不依赖另一台 Carrel A 代转会话，也不得要求 Carrel 托管中继或云账号。

#### Scenario: Access without an intermediary computer
- **WHEN** A 关闭，但 B 保持运行且访问端能到达 B 的保存地址
- **THEN** 访问端仍可从保存入口直接打开 B 并完成授权连接

#### Scenario: Protect pairing and session data
- **WHEN** 客户端完成配对并查看或操作会话
- **THEN** 配对码和密钥材料不进入普通 URL 查询参数或诊断日志，会话正文与控制数据只在验证后的加密通道内传输

### Requirement: Permissions and immediate revocation

目标 SHALL 在服务端区分仅查看与可操作权限，并在每次有副作用的操作执行前检查当前授权。降为仅查看或撤销授权 SHALL 使后续输入和生命周期操作失效，并释放该客户端持有的终端尺寸控制。

#### Scenario: Watch-only client
- **WHEN** 仅查看客户端尝试输入、调整真实终端尺寸、新建、停止或恢复会话
- **THEN** 目标拒绝操作，查看列表、历史和输出仍可使用

#### Scenario: Revoke connected client
- **WHEN** 用户在目标电脑撤销某客户端授权
- **THEN** 对应连接被关闭，未执行的操作被拒绝，重连须重新配对

#### Scenario: Permission changes while an operation waits
- **WHEN** 操作仍在排队时客户端被降权
- **THEN** 该操作在执行前失败，不沿用入队时的权限
- **AND** 已完成的进程动作不会被声称已自动回滚

### Requirement: Availability follows the Carrel application

被访问电脑 SHALL 仅在 Carrel 运行且远程访问开启时提供会话访问。关闭窗口或关闭访问 SHALL 关闭连接；客户端保留设备记录并呈现离线，不将设备离线当作所有 Agent 进程已经停止。

#### Scenario: Host closes and reopens
- **WHEN** 目标关闭 Carrel 窗口，之后使用原数据目录重新打开并开启访问
- **THEN** 客户端先显示离线，之后可重新认证并刷新真实会话状态
- **AND** 客户端不因重连自动新建或恢复 Agent

#### Scenario: Observing client disconnects
- **WHEN** 访问端关闭窗口、离开会话或网络断开
- **THEN** 目标的现有会话继续按其本机生命周期运行

### Requirement: Capability-aware compatibility

连接 SHALL 协商目标支持的目录、历史、Chat、终端和生命周期能力。客户端 SHALL 仅提供目标支持且权限允许的操作；现有单机手机连接与已保存配对 SHALL 保持可用。

#### Scenario: New client reaches an older host
- **WHEN** 目标只能提供旧版运行中会话列表和输入能力
- **THEN** 客户端使用可用能力，停止、恢复和历史等缺失功能显示不可用及原因，不发送目标无法理解的动作

#### Scenario: Existing phone after host upgrade
- **WHEN** 原手机使用已有配对访问升级后的目标
- **THEN** 原有会话查看和输入继续工作，新增能力不会要求无故重新配对
