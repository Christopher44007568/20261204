package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"
	"strings"

	"emailsafe/internal/scanner"
)

func cmdScan(args []string) error {
	fs := flag.NewFlagSet("scan", flag.ContinueOnError)
	asJSON := fs.Bool("json", false, "以 JSON 输出报告")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		failFlag(fs, "scan 需要一个模板文件参数")
	}
	html, err := readTemplate(fs.Arg(0))
	if err != nil {
		return err
	}
	report := scanner.Scan(html, scanner.DefaultRules())
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(report)
	}
	printReport(report)
	return nil
}

func printReport(r *scanner.Report) {
	fmt.Printf("扫描完成（纯本地，未发起任何网络请求）\n")
	fmt.Printf("问题总数: %d | 外部资源: %d | 不可见跟踪: %d\n\n",
		r.Total, r.ExternalResources, r.TrackingPixels)
	for _, is := range r.Issues {
		fmt.Printf("#%d [%s/%s] 行%d  %s\n", is.ID, is.Category, is.Severity, is.Line, is.Title)
		fmt.Printf("    片段: %s\n", compact(is.Snippet))
		fmt.Printf("    处置: %s → %s\n", is.Action, replacementText(is))
		fmt.Printf("    建议: %s\n", is.Suggestion)
		if is.Rules != nil {
			fmt.Printf("    规则: 最终采用=%s (%s)\n", is.Rules.Applied, is.Rules.Effective)
			if len(is.Rules.Considered) > 1 {
				fmt.Printf("    规则冲突: %s\n", formatConflict(is.Rules.Considered))
				fmt.Printf("    采用原因: %s\n", is.Rules.Reason)
			}
		}
		fmt.Println()
	}
}

func replacementText(is scanner.Issue) string {
	switch is.Action {
	case scanner.ActionRemoveTag, scanner.ActionRemoveAttr, scanner.ActionRemoveContents:
		return "删除"
	case scanner.ActionRemoveDecl:
		return "删除危险声明"
	case scanner.ActionRewriteURL:
		return is.Replacement
	case scanner.ActionNeutralizeTag:
		return compact(is.Replacement)
	default:
		return is.Replacement
	}
}

func formatConflict(refs []scanner.RuleRef) string {
	parts := make([]string, 0, len(refs))
	for _, r := range refs {
		parts = append(parts, fmt.Sprintf("%s[%s,p%d]", r.ID, r.Decision, r.Priority))
	}
	return strings.Join(parts, " vs ")
}

func compact(s string) string {
	s = strings.ReplaceAll(s, "\n", " ")
	s = strings.Join(strings.Fields(s), " ")
	if len(s) > 120 {
		s = s[:120] + "..."
	}
	return s
}
