package main

import (
	"flag"
	"log"
	"os"
	"path/filepath"

	"agentdesk/internal/desktop"
)

func main() {
	data := flag.String("data", "", "工作区数据目录")
	project := flag.String("project", "", "打开或添加项目")
	smoke := flag.String("smoke", "", "运行原生窗口与终端自检，结果写入指定目录")
	flag.Parse()
	if *data == "" {
		base, err := os.UserConfigDir()
		if err != nil {
			log.Fatal(err)
		}
		*data = filepath.Join(base, "AgentDesk")
	}
	if err := desktop.Run(*data, *project, *smoke); err != nil {
		log.Fatal(err)
	}
}
