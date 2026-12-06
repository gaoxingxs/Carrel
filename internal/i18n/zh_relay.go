package i18n

func init() {
	for k, v := range map[string]string{
		"Custom Relay":             "自定义中继",
		"Relay URL":                "中继地址",
		"Relay token":              "中继密钥",
		"Enter a relay token":      "请填写中继密钥",
		"Relay rejected the token": "中继密钥验证失败",
		"Enter a valid relay URL":  "请输入有效的中继地址（如 https://relay.example.com）",
	} {
		zh[k] = v
	}
}
