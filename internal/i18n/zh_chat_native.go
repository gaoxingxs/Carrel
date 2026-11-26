package i18n

func init() {
	for k, v := range map[string]string{
		"Completed":         "已完成",
		"Stopped":           "已停止",
		"Subagent":          "子智能体",
		"Read only":         "只读",
		"Subagents (%d)":    "子智能体（%d）",
		"View subagent":     "查看子智能体",
		"View subagent %s":  "查看子智能体 %s",
		"Close subagents":   "关闭子智能体",
		"Choose a subagent": "选择子智能体",
		"Status unknown":    "状态未知",
		"The agent has not saved a child conversation yet": "智能体尚未保存子会话记录",
	} {
		zh[k] = v
	}
}
