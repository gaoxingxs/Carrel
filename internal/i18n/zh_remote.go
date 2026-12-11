package i18n

func init() {
	for k, v := range map[string]string{
		"Syncing device state…":                               "正在同步设备状态…",
		"Start a session on %s":                               "在 %s 上开始会话",
		"New session in %s":                                   "在 %s 中新建会话",
		"No launchable agents on this device":                 "此设备暂无可启动的智能体",
		"Remote inspector":                                    "远程检查器",
		"This device does not support remote file inspection": "此设备不支持远程文件浏览",
		"This device does not support remote Git inspection":  "此设备不支持远程 Git 检查",
		"Select a remote project to inspect files":            "选择一个远程项目以浏览文件",
		"Select a remote project to inspect Git":              "选择一个远程项目以查看 Git 状态",
		"Binary file (%d bytes)":                              "二进制文件（%d 字节）",
		"Preview truncated":                                   "预览已截断",
		"Empty folder":                                        "空文件夹",
		"Working tree clean":                                  "工作区干净",
		"No commits":                                          "暂无提交",
		"Back":                                                "返回",
		"Loading…":                                            "加载中…",
		"Web shell URL":                                       "托管 Web 入口",
		"Hosted web shell URL must use https://":              "托管 Web 入口必须使用 https:// 地址",
		"Device connection is busy":                           "设备连接繁忙",
	} {
		zh[k] = v
	}
}
