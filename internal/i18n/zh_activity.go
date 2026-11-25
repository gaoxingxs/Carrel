package i18n

func init() {
	for k, v := range map[string]string{
		"Processing…":       "处理中…",
		"Completed: %s":     "已完成：%s",
		"Reading %s":        "正在读取 %s",
		"Editing %s":        "正在修改 %s",
		"Searching %s":      "正在搜索 %s",
		"Listing %s":        "正在列出 %s",
		"Running %s":        "正在执行 %s",
		"Browsing %s":       "正在访问 %s",
		"Calling %s":        "正在调用 %s",
		"Replied: %s":       "已回复：%s",
		"Failed: %s":        "执行失败：%s",
		"Last activity: %s": "最近操作：%s",
		"Interrupted":       "已中断",
	} {
		zh[k] = v
	}
}
