# remote-session-access Specification

## Purpose

让已授权客户端查看并操作目标电脑上的真实会话，包括运行状态、对话与终端、已停止会话历史以及启动和恢复。确保远程命令在正确设备及进程上执行，且断线、重连和多端并发不会产生未经用户预期的副作用。

## Requirements

### Requirement: Device-scoped session directory

目标 SHALL 提供其已有项目、工作树、运行中和已停止会话的目录，包含可用操作及父子关系。客户端 SHALL 以所属设备区分会话身份，并将离线状态与会话运行状态分开呈现。

#### Scenario: Identical identifiers on two hosts
- **WHEN** A 和 B 返回相同的项目或会话标识
- **THEN** 客户端将它们呈现为各自设备的独立对象，任何动作只发送至用户选定的所属设备

#### Scenario: Stopped session remains available
- **WHEN** 会话停止但未被用户从目标电脑移除
- **THEN** 目录保留该会话，并按实际能力提供历史查看及恢复／重新启动入口

#### Scenario: Parent and child sessions
- **WHEN** 目标存在父会话和子会话
- **THEN** 客户端保留它们的归属关系，并可分别查看目标允许访问的会话

### Requirement: View remote conversation and terminal state

客户端 SHALL 按目标能力显示对话、交互问题和真实终端输出，历史快照 SHALL 明确表示为非运行状态。读取记录和运行 Agent SHALL 发生在所属电脑，不依赖访问端具有相同文件路径或安装相同 CLI。

#### Scenario: Open running session from another computer
- **WHEN** 用户在电脑 A 打开电脑 B 的会话
- **THEN** A 显示 B 提供的对话或终端内容，B 的现有 CLI 进程保持运行，不额外启动第二个 Agent

#### Scenario: Transcript unavailable
- **WHEN** 某 Agent 不支持结构化对话，或记录已不可读
- **THEN** 客户端说明对话不可用并保留可用的终端入口，不生成伪造的聊天记录

#### Scenario: Limited terminal backend
- **WHEN** 目标只支持现有文本终端预览而非完整终端流
- **THEN** 客户端明确呈现能力限制，提供目标实际支持的预览与输入，不将文本快照伪装成完整终端

### Requirement: Remote input reaches the original process

可操作客户端 SHALL 能发送消息、回答审批／问卷以及向目标终端输入和粘贴；目标 SHALL 按现有 Agent 输入适配和问题状态校验执行。过期问题或已结束进程 SHALL 拒绝输入，而非隐式启动会话。

#### Scenario: Approve a current prompt
- **WHEN** 用户回答目标当前等待的审批或问卷
- **THEN** 目标验证问题仍有效后向对应进程提交回答，客户端获得成功或明确错误

#### Scenario: Another viewer already answered
- **WHEN** 当前问题已经被其他端处理，旧页面再次提交旧答案
- **THEN** 目标拒绝旧答案并刷新状态，不把它当作新提示的回答

#### Scenario: Send to an ended session
- **WHEN** 用户向刚结束的会话发送消息或终端输入
- **THEN** 目标返回会话已结束，不自动恢复或创建新会话

### Requirement: Shared terminal size coordination

完整终端连接 SHALL 协调本机与远端的实际终端尺寸，保持输出和尺寸变化的顺序；仅查看客户端 SHALL 不改变尺寸。离开视图、降权或断线后 SHALL 释放控制，迟到的关闭消息不得覆盖新视图的尺寸。

#### Scenario: Desktop and phone alternate input
- **WHEN** 手机操作终端后，本机用户开始键盘输入或粘贴
- **THEN** 目标在交付本机输入前恢复本机尺寸，CLI 始终只有一个真实进程

#### Scenario: Old viewer closes after a new viewer opens
- **WHEN** 新视图已取得尺寸控制，旧视图的关闭事件随后到达
- **THEN** 新视图尺寸保持有效，已关闭视图不再接收输出或持有控制

### Requirement: Create sessions in an existing remote checkout

可操作客户端 SHALL 能选择目标已有项目／工作树及可启动 Agent 或 Shell 新建会话。目标 SHALL 使用其自身配置、凭据与目录，并校验启动限制；远程创建不得切走目标电脑用户正在查看的会话。

#### Scenario: Start a remote agent
- **WHEN** 用户从访问端在 B 的已有工作树中选择已安装 Agent 并新建
- **THEN** B 在该工作树创建一个会话，客户端获得会话标识，B 的当前选中视图保持不变

#### Scenario: Checkout or agent becomes unavailable
- **WHEN** 提交后工作树已移除、Agent 不可用或目标达到会话数量限制
- **THEN** 新建失败并返回原因，不回退到其他目录或其他 Agent

### Requirement: Stop with explicit scope

停止 SHALL 由用户明确触发并确认目标设备、会话及子会话影响，终止目标指定的运行实例且保留会话记录。关闭访问视图 SHALL 只分离连接；目标不得把“已接受停止”当成“进程已退出”。

#### Scenario: Confirm stop
- **WHEN** 用户确认停止一个运行中的远端会话
- **THEN** 目标请求终止该实例，并在确认进程退出后才报告停止成功
- **AND** 失败时保留可核查的当前状态和失败原因

#### Scenario: Stop parent session
- **WHEN** 用户准备停止一个具有子会话的父会话
- **THEN** 确认界面说明会停止执行时受目标本机父子停止规则影响的全部子会话，包含确认后新增的子会话；既有脱离父会话生命周期的例外按本机规则处理
- **AND** 服务端发现被确认的父进程实例已变化时拒绝旧请求，但不因子会话清单变化而再次要求确认

#### Scenario: Child starts after stop preview
- **WHEN** 用户已确认停止父会话，而执行前又出现受该父会话生命周期约束的子会话
- **THEN** 停止按执行时的父子关系影响该子会话，不将之前的预览清单当作固定范围

#### Scenario: Close a remote tab
- **WHEN** 用户关闭访问端的远端标签页而未执行停止
- **THEN** 只释放该视图连接，目标进程继续运行

### Requirement: Resume stopped conversations with truthful semantics

恢复／重新启动 SHALL 仅作用于已停止会话。有可用外部会话 ID 时 SHALL 使用目标 Agent 的恢复方式；否则 SHALL 标注为重新启动原命令，不能承诺保留上下文。目标会话已经运行时 SHALL 返回现有实例或冲突，不启动副本。

#### Scenario: Resume known conversation
- **WHEN** 用户恢复有有效外部会话 ID 的已停止 Agent 会话
- **THEN** 目标使用对应 CLI 的恢复参数和原工作目录启动，并保留稳定的会话归属

#### Scenario: No conversation identifier
- **WHEN** 会话没有可恢复的外部会话 ID
- **THEN** 界面显示重新启动，执行时使用原命令，不宣称恢复了 Agent 上下文

#### Scenario: Resume fails
- **WHEN** 原目录消失或 CLI 拒绝恢复指定会话
- **THEN** 目标返回失败，不静默改成新对话或切换至项目主目录

### Requirement: Mutations have recoverable receipts

新建、停止和恢复 SHALL 使用可查询的操作标识，返回已接受、执行中、成功、失败或结果未知。相同操作标识和内容 SHALL 不重复执行；同标识不同内容 SHALL 被拒绝。回执缺失、过期或目标重启后不确定的动作 SHALL 不自动重发执行。

#### Scenario: Acknowledgement lost
- **WHEN** 新建已执行但确认回包丢失，客户端随后重连
- **THEN** 客户端查询原操作结果并重新获取目录，不自动创建第二个会话

#### Scenario: Duplicate delivery on two connections
- **WHEN** 同一授权客户端从两个连接提交相同操作标识和内容
- **THEN** 目标最多接受一次执行，并为两个连接提供同一操作结果

#### Scenario: Receipt no longer available
- **WHEN** 查询的回执已过期或目标重启后无法判断原动作是否完成
- **THEN** 客户端显示结果未知并允许刷新核对，不把未知解释为失败后自动重试

### Requirement: Reject stale process actions

针对已有会话的副作用 SHALL 绑定目标服务运行期及会话的运行实例，并由目标在执行前校验。并发的新建／恢复及停止 SHALL 遵守每会话的串行状态约束，客户端选择变化不得改变已发请求的归属。

#### Scenario: Late stop after resume
- **WHEN** 原进程已停止且会话已恢复为新进程，旧停止请求才到达
- **THEN** 目标拒绝旧请求，新进程继续运行

#### Scenario: Concurrent resume requests
- **WHEN** 两个客户端同时恢复同一个已停止会话
- **THEN** 最多启动一个实例，另一请求获得现有实例或冲突结果

### Requirement: Bound remote content work

目标 SHALL 按客户端实际查看的会话提供正文与终端订阅，目录与历史 SHALL 支持有界分页或增量获取。关闭视图及慢客户端 SHALL 不造成无限缓存，或阻塞其他客户端和目标本机交互。

#### Scenario: Many saved sessions
- **WHEN** 目标有大量历史会话但访问端只打开一条
- **THEN** 目标不扫描并传输所有会话正文，客户端只为打开的会话分配内容视图

#### Scenario: Slow viewer
- **WHEN** 某客户端持续无法消费输出
- **THEN** 其队列保持有界，目标采取背压或断开并允许重新订阅，其他视图及本机继续工作
