# 完整对话搜索

搜索 Claude Code、Codex、Pi、CodeBuddy Code、Antigravity CLI、OpenCode 的提问、AI 回复、工具输入和工具输出。使用现有 CLI 持久化记录，不启动 Agent、不发送请求、不上传内容。OpenCode 从只读 SQLite/WAL 懒读；Antigravity 受源 transcript 自身截断范围限制。格式与能力差异见 [Agent 适配](agent-adapters.md)。

## 交互

- **Chat**：右上角放大镜、右侧提问导航中的搜索入口、Ctrl+F / Ctrl+Shift+F（macOS ⌘F）打开内联搜索框。Enter / Shift+Enter 和上下箭头切换匹配，Esc 关闭。当前命中用较深底色，其他命中用较浅底色。跳转自动展开工具调用及输出。长正文显示命中附近的原文，高亮时使用原文文本；「查看全文」仍可打开完整消息。
- **左侧搜索**：按「项目 → 会话 → 对话内容」分组，匹配的项目全部置顶，以文件夹图标、加粗名称和关键词高亮区分；空项目也可搜索。会话默认显示六条，保留完整父子路径，其余通过「显示更多」展开。搜索范围以「全部项目 / 当前项目」两个选项明确显示。点击项目或 Enter 选中项目后清空搜索并展开该项目；打开会话或正文命中则保留查询，方便返回其他结果。上下键选择，Esc 清空搜索。名称、片段和结果行继续缓存，列表虚拟化渲染。
- **快捷搜索**：保留命令、项目、会话名称，前六项名称匹配之后展示对话片段，其余名称匹配仍可继续滚动查看。上下键及 Enter 选择并打开。Windows/Linux 的 Ctrl+K 在 Chat 或无终端时可用；Ctrl+Shift+K / Ctrl+Shift+P 在各视图可用；macOS 使用 ⌘K。Terminal 继续保留原 CLI 的 Ctrl+K。
- 历史会话即使没有终端快照也可只读打开。只有明确点击恢复 / 重启才启动 CLI。

搜索是大小写不敏感的字面子串匹配，支持中文单字、双字、标点和代码。Chat 每页最多 200 处，跨会话每页 60 处；更多结果继续翻页。计数末尾的「+」表示还有后续结果，不为计算总数扫描所有命中。第一次搜索才建立本地索引，建索引期间显示状态并逐批返回已有结果。

## 性能设计

`CLI JSONL → 后台增量解析 → 本地 SQLite FTS5 → 有限结果 → 原生虚拟列表`

- 180 ms 输入防抖；修改查询、关闭搜索或隐藏 Chat 时取消旧任务，主线程通过请求序号拒绝迟到结果。所有读盘、JSON 解析、数据库写入和查询均在后台。
- 三个入口共用单个索引实例、单个数据库连接，串行处理磁盘工作。索引保存在数据目录的 `conversation-search-v1.db`，关闭应用时关闭连接。不搜索时不启动索引轮询。
- 中文和英文都使用 Unicode 单字 / 双字倒排索引；候选结果再做精确子串校验。索引不保存词位置，减少体积。单会话查询在倒排索引中同时限定会话。
- 每批最多 512 条记录、约 2 MiB；单条记录沿用 Chat 的 16 MiB 上限。利用 Chat 解析回调取得完整消息，不逐条重新打开和解析源文件。
- 8 KiB 文本块，边界重叠 1,028 字节；查询最长 1,024 UTF-8 字节，跨块匹配不会丢失。图片载荷不参与索引。
- 持久化文件偏移、首部和追加边界摘要。重启后恢复索引进度；新增数据只读新增部分，替换、截断和检测到的重写会重建该会话。写入和检查点在同一事务提交，取消不会留下半批数据。
- SQLite 页缓存上限约 4 MiB，正文保留在数据库。全局搜索使用会话变更通知，并复用最多两秒的文件验证结果；通知改变立即失效。重新打开搜索会核对文件，未收到通知的外部变更在下次超过缓存期的查询时核对。已有目录发现机制通知变化时，打开的全局结果最多每秒刷新一次。
- 已有 Chat 正文缓存预算保持不变。高亮片段与结果行缓存只随查询或结果变化重建；大消息定位时只排版命中附近最多 6,000 字节，避免整段长文本进入布局。结果列表使用 MyGo 原生虚拟列表。

## 本机基准

Windows、Intel Core i7-1165G7、MyGo v0.10.0。数据由测试生成，不读取私人会话。

| 场景 | 测量 |
| --- | ---: |
| 单会话 10,000 条消息，原文件 5.9 MiB，首次建索引 | 1.43 s |
| 上述索引、WAL、SHM 合计 | 15.5 MiB |
| 同一索引查询长关键词 | 4.66 ms/op |
| 同一索引查询中文双字 / 单字 | 0.55 / 0.47 ms/op |
| 同一索引无匹配查询 | 0.57 ms/op |
| 1,000 个会话、共 10,000 条消息，首次建索引 | 3.17 s |
| 1,000 个会话，连续长关键词 / 中文 / 无匹配查询 | 5.29 / 0.91 / 2.10 ms/op |
| 10,000 轮对话，搜索结果显示期间的原生测试帧 | 1.24 ms/frame，约 12 KiB/frame |
| 左侧搜索：100 个项目、10,000 个会话，项目置顶并复用缓存 | 0.95 ms/frame，约 6.9 KiB/frame |

查询时间包含检查源文件与读取结果，不含 180 ms 防抖。千会话连续查询使用两秒验证缓存；所有文件重新验证时约 55–76 ms。本机同时编译或运行测试时曾测到更长耗时，不能将此表当作性能保证。测试帧不是 GPU FPS，也不是输入到屏幕的端到端延迟。磁盘体积与正文、重复词及工具输出差异有关。

复现：

```powershell
go test ./internal/conversationsearch -run '^$' -bench BenchmarkSearch -benchmem -benchtime=500ms -count=1 -v
$env:MYGO_GHOSTTY_VT = '<ghostty-vt.dll 的完整路径>'
go test -tags=mygo_nowebview ./internal/desktop -run '^$' -bench BenchmarkSearchResultsFrame -benchmem -benchtime=500ms -count=1
go test -tags=mygo_nowebview ./internal/desktop -run '^$' -bench BenchmarkSidebarSearchFrame -benchmem -benchtime=500ms -count=1
```

## 边界与验证

索引的是持久化的主会话文本，不做图片 OCR；源格式中被 Chat 排除的 meta / sidechain / thinking 记录不加入。单条 JSONL 超过 16 MiB 时沿用现有跳过行为。未支持 Chat 记录解析的 Agent 不纳入全文搜索。数据保留在本机；删除应用列表中的会话后不再返回它的索引结果。

测试覆盖完整长正文、工具输出、Unicode、跨文本块、字面特殊符号、重复命中分页、增量读取、重启复用、重写、已移除来源、过期查询取消、原生高亮绘制、下一处 / 上一处、自动展开、跨项目范围、历史只读跳转和快捷搜索。原生窗口自检使用合成记录与真实 Shell PTY，不执行 Agent 任务。

完整回归中的 `TestChatNativePTYRoundTrip` 与 `TestChatNativePTYQuestionnaire` 在现有环境发生发送等待超时；两项测试在未修改基线（`cbf7275`）均于同一行复现。搜索测试与这两个测试的状态分别报告，不将完整测试集记为通过。


本轮原生窗口自检通过：`nativeWindow=true`、`webview=false`、`ptyRoundTrip=true`、`chatAnchorsAndTerminal=true`。该项现在包含完整回复搜索与下一处跳转。自检进程已正常退出。进程峰值工作集约 176.8 MiB、报告时 Go 堆约 30.8 MiB，包含整个应用、Git、终端与搜索，不能视为搜索净增内存。报告和截图位于 `artifacts/search-verification/`。
