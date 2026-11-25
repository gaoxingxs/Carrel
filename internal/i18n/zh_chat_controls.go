package i18n

func init() {
	for k, v := range map[string]string{
		"Choose model":           "选择模型",
		"Choose thinking effort": "选择思考等级",
		"Thinking":               "思考",
		"Choose branch":          "选择分支",
		"Filter branches":        "筛选分支",
		"Switch to branch %s":    "切换到分支 %s",
		"No local branches":      "没有本地分支",
		"Wait for the agent or Git operation to finish": "等待智能体或 Git 操作完成",
		"The branch changed; reopen the branch chooser": "分支已发生变化，请重新打开分支选择",
		"Select model":            "选择模型",
		"Select Model and Effort": "选择模型与思考等级",
		"Select a model":          "选择模型",
		"Select reasoning effort": "选择思考等级",
		"Select Reasoning Effort": "选择思考等级",
		"Select reasoning level":  "选择思考等级",
		"Select effort":           "选择思考等级",
		"Thinking Level":          "思考等级",
		"Previous option":         "上一项",
		"Next option":             "下一项",
		"Lower thinking effort":   "降低思考等级",
		"Higher thinking effort":  "提高思考等级",
		"Use for this session":    "用于本次会话",
	} {
		zh[k] = v
	}
}
