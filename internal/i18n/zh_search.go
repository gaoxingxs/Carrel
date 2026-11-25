package i18n

func init() {
	for k, v := range map[string]string{
		"Search projects and conversations":           "搜索项目和完整对话",
		"Conversation history":                        "会话记录",
		"Previous":                                    "上一页",
		"Search conversation":                         "搜索完整对话",
		"Previous match":                              "上一处",
		"Next match":                                  "下一处",
		"All projects":                                "全部项目",
		"Current project":                             "当前项目",
		"Searching conversation content…":             "正在搜索对话内容…",
		"Indexing conversations %d / %d":              "正在索引对话 %d / %d",
		"%d conversations unavailable":                "%d 个会话暂时无法读取",
		"Search commands, projects and conversations": "搜索命令、项目和完整对话",
		"Conversation content":                        "对话内容",
	} {
		zh[k] = v
	}
}
