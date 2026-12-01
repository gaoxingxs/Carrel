package i18n

func init() {
	for k, v := range map[string]string{
		"About":                   "关于",
		"Version":                 "版本",
		"Development build":       "开发版本",
		"Check for updates":       "检查更新",
		"Checking for updates…":   "正在检查更新…",
		"Download update":         "下载新版",
		"GitHub":                  "GitHub",
		"Release notes":           "发行记录",
		"Report an issue":         "问题反馈",
		"No public release found": "未找到公开发行版本",
		"GitHub request limit reached. Try again later.":                   "GitHub 请求次数已达上限，请稍后再试。",
		"Couldn't check for updates. Check your connection and try again.": "检查更新失败，请检查网络后重试。",
		"Latest release: v%s":        "最新发行版本：v%s",
		"New version available: v%s": "发现新版本：v%s",
		"You're up to date":          "已是最新版本",
		"Couldn't open the browser":  "无法打开浏览器",
	} {
		zh[k] = v
	}
}
