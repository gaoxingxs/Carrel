# device-session-navigation Specification

## Purpose

为桌面和手机提供一致的设备归属与会话导航，让用户在不同电脑之间继续工作。设备切换时保留可理解的上下文，同时隔离项目、历史、草稿、输入、通知和终端连接，避免把操作发送到错误电脑。

## Requirements

### Requirement: Native desktop device navigation

桌面 SHALL 在原生界面提供本机和已添加设备入口，按设备浏览项目、工作树与会话；远端 Chat／终端 SHALL 使用原生视图。远端地址和路径 SHALL 不被当作本机文件或项目用于本机操作。

#### Scenario: Select a remote session
- **WHEN** 用户选择 B 的某条会话
- **THEN** 会话所属设备清晰可见，视图显示 B 的内容，操作发往 B
- **AND** 远端文件、Git 或本机外部编辑器等本次未支持的功能不对 B 的路径执行本地动作

#### Scenario: Return to local work
- **WHEN** 用户从 B 切回本机
- **THEN** 原本机项目、选中会话及视图状态恢复，不被 B 的记录覆盖

### Requirement: Mobile device picker

手机 SHALL 提供设备选择入口和扫码添加流程，选择后显示目标电脑的项目与会话。首版 SHALL 允许切换时导航至目标自己的页面；切换不得要求另一台电脑继续在线，已完成配对且来源地址未变时不得要求重复扫码。

#### Scenario: Switch between paired computers
- **WHEN** 手机在 A 页面选择已配对且可达的 B
- **THEN** 页面进入 B，显示 B 的名称、权限及会话，设备选择列表仍可用于切回 A

#### Scenario: Add another computer by scanning
- **WHEN** 用户在手机添加设备流程中扫描有效的 B 配对二维码
- **THEN** 流程在保留已有设备入口的同时完成 B 的独立配对
- **AND** 不具备相机扫描条件时提供二维码图片导入或粘贴链接入口

#### Scenario: Open a saved target after another computer closes
- **WHEN** A 已关闭，用户打开之前保存的 B 地址
- **THEN** B 自己提供页面和访问服务，用户不需要先恢复 A

### Requirement: Browser origin boundaries are respected

手机 SHALL 在页面地址切换时保留可切换的设备目录，同时把私钥和配对凭据限制在其浏览器来源内。设备目录中的名称、地址和公钥 SHALL 不等同于访问授权；导入目录不得覆盖已确认的不同公钥。

#### Scenario: Carry device choices across pages
- **WHEN** 用户从 A 导航到 B，再从 B 返回 A
- **THEN** 两边均可保留设备选择入口，原来源的身份可复用，私钥和其他设备的配对码未随目录传递

#### Scenario: Conflicting imported entry
- **WHEN** 待导入目录包含与本地已确认记录不同的目标公钥
- **THEN** 系统保留原信任记录并要求用户核对，不静默连接替换后的设备

### Requirement: Switching isolates requests and view state

客户端 SHALL 按设备及会话保存草稿、选中视图和操作回执关联。切换 SHALL 取消旧视图订阅和尺寸控制，并拒绝迟到响应更新新视图；发送动作 SHALL 捕获明确的目标，不受后续选择变化影响。

#### Scenario: Switch while a response is delayed
- **WHEN** A 的正文或终端数据在用户已切换 B 后才到达
- **THEN** 该数据不会出现在 B 的视图中，也不会恢复 A 的输入或尺寸控制

#### Scenario: Draft and pending operation during switching
- **WHEN** 用户在 A 留有未发送草稿或已提交但未确认的新建操作，然后切到 B
- **THEN** 草稿不自动发送，操作结果仍归属 A，B 的输入框和操作状态不被替换

#### Scenario: Browser back and forward
- **WHEN** 手机浏览器前进或后退恢复旧设备页面
- **THEN** 页面重新确认目标连接与会话状态后才允许输入，不使用旧连接直接发送缓存操作

### Requirement: Offline and permission states remain truthful

界面 SHALL 区分未配对、连接中、已连接、离线、被撤权及能力不支持。断线 SHALL 停止可操作输入；保留的内容 SHALL 标注为上次状态。手机跨站导航失败时 SHALL 允许通过浏览器返回原设备入口，不显示假成功。

#### Scenario: Existing connection lost
- **WHEN** 目标连接中断但客户端仍有会话缓存
- **THEN** 视图显示离线或重连状态，禁用输入并保留未发送草稿，不宣称缓存仍是实时内容

#### Scenario: Target page is unreachable
- **WHEN** 手机切换后目标页面无法加载
- **THEN** 原页面的设备目录仍保留，用户可返回并选择另一设备，无需删除已有配对

### Requirement: Subscribe according to visible work

手机 SHALL 只订阅当前设备的会话正文和终端；桌面 SHALL 仅为实际显示的会话维持内容流，已保存设备不得自动加载所有正文或分配终端视图。切换或关闭后 SHALL 回收旧订阅。

#### Scenario: Many saved devices with one active view
- **WHEN** 用户保存多台设备，但只打开 B 的一个会话
- **THEN** 其他设备不产生后台会话正文或终端流，活动内容连接数量不随历史会话数量增长

#### Scenario: Repeated switching
- **WHEN** 用户反复切换设备和会话
- **THEN** 旧订阅、尺寸控制及非活动终端视图被回收，不发生持续累积

### Requirement: Notifications identify their host

已有远程通知 SHALL 保留目标设备和会话归属，点击后进入对应设备；动作型通知 SHALL 重新验证目标身份、权限及问题状态。切换设备不得把原通知动作发送到当前显示的另一电脑。

#### Scenario: Respond to a notification while viewing another device
- **WHEN** 手机正在查看 B，却点击来自 A 的审批通知
- **THEN** 页面进入并验证 A，再核对问题是否仍有效；任何回答均不会发送至 B

### Requirement: Local-Parity Remote Sidebar Structure and Ordering
The desktop remote sidebar SHALL present a paired device's projects, worktrees, running sessions, and general chats using the same mental model as the local Carrel workbench, without duplicating a project's main checkout as a nested same-name row.

#### Scenario: Main checkout merged into project row
- **WHEN** a remote host reports a `project` entry and its corresponding main `checkout` entry (`CheckoutKey(projectID, "")`)
- **THEN** the sidebar renders sessions belonging to the main checkout directly under the `project` row
- **AND** nested `checkout` rows are rendered only for additional non-main worktrees.

#### Scenario: Sessions ordered by recency with Running and General sections
- **WHEN** a remote directory contains multiple sessions across projects and `General`
- **THEN** sessions within each project/worktree and `Chats` section are ordered by `Updated` descending (most recent first) rather than alphabetically
- **AND** active (`running` or `starting`) sessions appear in a top `Running` section for one-click access
- **AND** `General` project sessions appear in a dedicated `Chats` section separate from user projects.

#### Scenario: Client-side remote search filter
- **WHEN** the user types a query in the remote sidebar search box
- **THEN** the sidebar filters visible remote projects, worktrees, and sessions in memory without issuing extra network requests or mutating `workspace.State`.

#### Scenario: Immediate session sync on selection
- **WHEN** the user clicks a remote session row in the sidebar or `Running` section
- **THEN** the desktop app immediately updates selection and triggers `syncDeviceConversation()` without waiting for the next polling timeout.

### Requirement: Unified Remote New Conversation and Operation Readiness
The desktop remote workspace SHALL provide a unified `New conversation` entry and stage for launching remote Agents (with an optional initial prompt) and SHALL clearly explain why remote operations are unavailable instead of silently disabling controls.

#### Scenario: Launch remote Agent with optional initial prompt
- **WHEN** an operator starts a new remote session with a target project/worktree (or `General`), a launchable Agent, and an optional initial prompt
- **THEN** the client submits an `operations/1` `create` operation carrying the optional `prompt` field
- **AND** the host resolves `General` via `sessionProject` without failing with `project_gone` and passes the prompt to `commandWithPrompt`
- **AND** upon receiving a `succeeded` receipt with a `sessionId`, the desktop client automatically selects and opens the newly created session as soon as it is present in the remote directory.

#### Scenario: Explicit disabled reason and no empty target controls
- **WHEN** the user is viewing a remote device that is offline, watch-only, missing `operations/1`, waiting for watermark sync, or has an active/unreviewed operation
- **THEN** the UI displays a clear, truthful reason why operations are currently unavailable
- **AND** when no project or checkout is selected, the UI never renders empty Worktree/Agent dropdowns.
