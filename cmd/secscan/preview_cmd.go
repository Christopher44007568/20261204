package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"os"

	"emailsafe/internal/scanner"
)

// PreviewResult is the explicit, machine-readable preview envelope.
type PreviewResult struct {
	Offline          bool                     `json:"offline"`
	ExternalRequests int                      `json:"external_requests_made"`
	OriginalIssues   int                      `json:"original_issues"`
	RemainingIssues  int                      `json:"remaining_issues"`
	ByCategory       map[scanner.Category]int `json:"remaining_categories"`
	PreviewFile      string                   `json:"preview_file"`
}

func cmdPreview(args []string) error {
	fs := flag.NewFlagSet("preview", flag.ContinueOnError)
	out := fs.String("o", "", "将中和后的预览 HTML 写入指定路径（默认临时文件）")
	asJSON := fs.Bool("json", false, "以 JSON 输出预览状态")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() != 1 {
		failFlag(fs, "preview 需要一个模板文件参数")
	}
	html, err := readTemplate(fs.Arg(0))
	if err != nil {
		return err
	}
	rules := scanner.DefaultRules()
	report := scanner.Scan(html, rules)

	sanitized := scanner.ApplyFixes(html, report, func(is scanner.Issue) bool {
		return is.Rules == nil || is.Rules.Effective != scanner.DecisionAllow
	})
	remaining := scanner.Scan(sanitized, rules)

	target := *out
	if target == "" {
		f, err := os.CreateTemp("", "email-safe-preview-*.html")
		if err != nil {
			return err
		}
		target = f.Name()
		_ = f.Close()
	}
	if err := os.WriteFile(target, sanitized, 0o600); err != nil {
		return err
	}

	res := PreviewResult{
		Offline: true, ExternalRequests: 0,
		OriginalIssues: report.Total, RemainingIssues: remaining.Total,
		ByCategory: remaining.ByCategory, PreviewFile: target,
	}
	if *asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		return enc.Encode(res)
	}
	fmt.Println("安全预览（离线，external_requests_made=0）")
	fmt.Printf("原始问题: %d → 预览剩余问题: %d\n", res.OriginalIssues, res.RemainingIssues)
	fmt.Printf("预览文件: %s\n", target)
	fmt.Println("说明: 预览与确认修复共用同一中和管线，重新扫描的剩余数量与本预览一致")
	return nil
}
