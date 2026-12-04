package i18n

func init() {
	for k, v := range map[string]string{
		"New conversation":                                               "开始会话",
		"Start a new conversation":                                       "开始新会话",
		"Ask anything, or leave empty to start an interactive session…":  "输入想聊的内容，或留空直接启动交互式会话…",
		"Chats":                                                          "通用对话",
		"Runs in Carrel data directory":                                  "将在 Carrel 数据目录中运行",
		"Project not found":                                              "未找到该项目",
		"Running agents":                                                 "运行中",
		"Running agent %s":                                               "运行中的智能体 %s",
		"Collapse running agents":                                        "收起运行中智能体",
		"Expand running agents":                                          "展开运行中智能体",
		"New group":                                                      "新建分组",
		"Rename group":                                                   "重命名分组",
		"Remove group":                                                   "删除分组",
		"Group":                                                          "分组",
		"Group name":                                                     "分组名称",
		"Enter a group name":                                             "请输入分组名称",
		"A group with this name already exists":                          "已存在同名分组",
		"e.g. Work, Personal, Open Source":                               "例如：工作、个人、开源项目",
		"Remove group “%s”? Its projects stay ungrouped.":                "删除分组“%s”？组内项目将保留为未分组。",
		"Ungrouped":                                                      "未分组",
		"Move to %s":                                                     "移动到 %s",
		"Remove from group":                                              "移出分组",
	} {
		zh[k] = v
	}
}
