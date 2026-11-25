package i18n

func init() {
	for k, v := range map[string]string{
		"No staged changes":       "没有已暂存的改动",
		"Commit message agent":    "提交信息 Agent",
		"Generate":                "生成",
		"Generate commit message": "生成提交信息",
		"Staged changes or HEAD changed; generate again":                                      "暂存内容或 HEAD 已变化，请重新生成",
		"Commit message generation timed out":                                                 "生成提交信息超时",
		"The draft was edited; generated message was not applied":                             "提交信息已被编辑，未覆盖为生成结果",
		"Commit message generation is not supported for %s":                                   "暂不支持用 %s 生成提交信息",
		"Update %s: this version does not support %s":                                         "请升级 %s：当前版本不支持 %s",
		"The agent did not return a commit message: %w":                                       "Agent 未返回提交信息：%w",
		"The agent returned an invalid response":                                              "Agent 返回的内容格式无效",
		"Could not read the agent's MCP configuration":                                        "无法读取 Agent 的 MCP 配置",
		"The generated commit message is too long":                                            "生成的提交信息过长",
		"The agent returned an empty commit message":                                          "Agent 返回的提交信息为空",
		"The agent returned too much output":                                                  "Agent 输出超出长度限制",
		"Choose an installed agent":                                                           "请选择已安装的 Agent",
		"Cannot use this agent wrapper for generation; configure its executable directly: %s": "无法通过此启动脚本生成提交信息，请在设置中填写 Agent 的可执行文件：%s",
	} {
		zh[k] = v
	}
}
