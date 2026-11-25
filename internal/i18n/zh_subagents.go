package i18n

func init() {
	for k, v := range map[string]string{
		"Task":                         "任务",
		"Start subagent":               "启动子 Agent",
		"Subagent task":                "子 Agent 任务",
		"Subagents require herdr-core": "子 Agent 需要 herdr-core",
		"The parent session is no longer running":                        "父会话已停止运行",
		"Enter a task for the subagent":                                  "请输入子 Agent 的任务",
		"Choose an agent for this task":                                  "请选择执行任务的 Agent",
		"Collapse subagents of %s":                                       "收起 %s 的子会话",
		"Expand subagents of %s":                                         "展开 %s 的子会话",
		"Stop this session and its subagents? Terminal history is kept.": "停止此会话及其子 Agent？终端历史会保留。",
	} {
		zh[k] = v
	}
}
