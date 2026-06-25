package main

import (
	"flag"
	"fmt"
)

const version = "0.1.0-dev"

func main() {
	showVersion := flag.Bool("version", false, "打印版本并退出")
	flag.Parse()
	if *showVersion {
		fmt.Println("miwifi-dashboard", version)
		return
	}
	fmt.Println("miwifi-dashboard", version, "- 用 --dump 或 --record(见后续任务)")
}
