// Command secscan is the local email-template security checker.
// All scans and previews are offline; the only HTTP component is the
// bundled mock API, which itself makes no outbound calls.
package main

import (
	"flag"
	"fmt"
	"os"
)

const usageText = `secscan — 邮件模板安全检查器（本地、离线）

用法:
  secscan scan    <file.html>                本地扫描并输出问题与替换建议
  secscan preview <file.html> [-o out.html]  离线安全预览，不发起任何外部请求
  secscan fix     <file.html>                交互式修复（预览/取消恢复/确认）
  secscan serve   [-addr 127.0.0.1:8641]     启动 Go mock API（空结果样例）
`

func main() {
	if len(os.Args) < 2 {
		fmt.Fprint(os.Stderr, usageText)
		os.Exit(2)
	}
	var err error
	switch os.Args[1] {
	case "scan":
		err = cmdScan(os.Args[2:])
	case "preview":
		err = cmdPreview(os.Args[2:])
	case "fix":
		err = cmdFix(os.Args[2:])
	case "serve":
		err = cmdServe(os.Args[2:])
	case "-h", "--help", "help":
		fmt.Print(usageText)
	default:
		err = fmt.Errorf("未知子命令 %q", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "错误: %v\n", err)
		os.Exit(1)
	}
}

func readTemplate(path string) ([]byte, error) {
	if path == "" {
		return nil, fmt.Errorf("缺少模板文件参数")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return nil, fmt.Errorf("读取模板失败: %w", err)
	}
	return b, nil
}

func failFlag(fs *flag.FlagSet, msg string) {
	fmt.Fprintln(os.Stderr, msg)
	fs.Usage()
	os.Exit(2)
}
