// 演示入口：回放事件关闭核查的正常路径与全部异常路径备选。
package main

import (
	"fmt"
	"strings"

	"incidentcloseout/simulator"
)

func main() {
	reports := simulator.New().RunAll()

	for _, r := range reports {
		fmt.Println(strings.Repeat("=", 72))
		fmt.Printf("事件 %s | 路径：%s | 判定：%s\n", r.IncidentID, r.Path, r.Outcome)
		fmt.Println(strings.Repeat("-", 72))
		for _, step := range r.Steps {
			mark := "✓"
			if !step.OK {
				mark = "✗"
			}
			line := fmt.Sprintf("  %s %s", mark, step.Action)
			if step.Detail != "" {
				line += " -> " + step.Detail
			}
			fmt.Println(line)
		}
		fmt.Println("  核查断言：")
		for _, a := range r.Assertions {
			fmt.Println("    " + a)
		}
	}
	fmt.Println(strings.Repeat("=", 72))

	allPass := true
	for _, r := range reports {
		if r.Outcome != simulator.OutcomeExpected {
			allPass = false
		}
	}
	if allPass {
		fmt.Println("全部模拟路径均符合预期。")
	} else {
		fmt.Println("存在不符合预期的模拟路径，请核查。")
	}
}
