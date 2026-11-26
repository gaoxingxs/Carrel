package i18n

func init() {
	for k, v := range map[string]string{
		"Commit":                    "提交",
		"Commit…":                   "提交…",
		"Continue commit…":          "继续提交…",
		"Hide commit message":       "收起提交信息",
		"Filter files":              "筛选文件",
		"Filter changed files":      "筛选变更文件",
		"Clear filter":              "清除筛选",
		"Change actions":            "变更操作",
		"Conflicts":                 "冲突",
		"Staged changes":            "已暂存",
		"Unstaged changes":          "未暂存",
		"Untracked files":           "未跟踪",
		"No matching files":         "没有匹配的文件",
		"Stage group":               "暂存此组",
		"Unstage group":             "取消暂存此组",
		"Unstage all changes":       "取消全部暂存",
		"Stage folder":              "暂存此目录",
		"Unstage folder":            "取消暂存此目录",
		"Staged diff %s":            "已暂存差异 %s",
		"Push…":                     "推送…",
		"Open file":                 "打开文件",
		"Staged version, read-only": "暂存版本，只读",
		"Review commit…":            "查看提交…",
		"Generating…":               "生成中…",
		"Mark %s as resolved":       "将 %s 标记为已解决",
	} {
		zh[k] = v
	}
}
