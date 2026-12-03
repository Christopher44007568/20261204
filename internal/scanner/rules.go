package scanner

// DefaultRules returns the built-in rule set. Deny rules have higher
// priority than allow rules; an explicit allowlist entry for trusted
// images demonstrates a conflict that the scanner must resolve visibly.
func DefaultRules() []Rule {
	return []Rule{
		{
			ID:       "deny-scripts",
			Decision: DecisionDeny,
			Priority: 100,
			Reason:   "邮件客户端会拦截或利用脚本，禁止任何可执行脚本与事件处理器",
			Matches: func(c *Issue) bool {
				return c.Category == CategoryScript
			},
		},
		{
			ID:       "deny-forms",
			Decision: DecisionDeny,
			Priority: 100,
			Reason:   "邮件内表单可被用于钓鱼，表单标签与提交控件必须无害化",
			Matches: func(c *Issue) bool {
				return c.Category == CategoryForm
			},
		},
		{
			ID:       "deny-dangerous-css",
			Decision: DecisionDeny,
			Priority: 100,
			Reason:   "expression/behavior/外部导入等 CSS 可触发执行或加载远程内容",
			Matches: func(c *Issue) bool {
				return c.Category == CategoryDangerousCSS
			},
		},
		{
			ID:       "deny-tracking",
			Decision: DecisionDeny,
			Priority: 100,
			Reason:   "不可见跟踪像素、零尺寸元素和隐藏跟踪输入会泄露收件人信息",
			Matches: func(c *Issue) bool {
				return c.Category == CategoryTracking
			},
		},
		{
			ID:       "deny-external",
			Decision: DecisionDeny,
			Priority: 100,
			Reason:   "外部链接与远程资源会在打开邮件时发起外部请求，需要改写或标记",
			Matches: func(c *Issue) bool {
				return c.Category == CategoryExternal
			},
		},
		// Lower-priority allow rule: a user-configured trusted image host.
		// It conflicts with deny-external and must lose deterministically.
		{
			ID:       "allow-trusted-cdn-images",
			Decision: DecisionAllow,
			Priority: 50,
			Reason:   "用户将该图片域名加入信任名单（示例冲突规则）",
			Matches: func(c *Issue) bool {
				if c.Category != CategoryExternal {
					return false
				}
				return contains(c.Snippet, "trusted-cdn.example.com/")
			},
		},
	}
}

func contains(haystack, needle string) bool {
	if len(needle) == 0 {
		return true
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

// Evaluate applies the rule set to one candidate issue and returns the
// final decision plus every matching rule, so rule conflicts are visible
// in the UI and the effective rule is explicit.
func Evaluate(rules []Rule, candidate *Issue) RuleResult {
	considered := []RuleRef{}
	winnerIdx := -1
	for idx := range rules {
		r := &rules[idx]
		if !r.Matches(candidate) {
			continue
		}
		considered = append(considered, RuleRef{ID: r.ID, Decision: r.Decision, Priority: r.Priority})
		if winnerIdx == -1 || higherPriority(r, &rules[winnerIdx]) {
			winnerIdx = idx
		}
	}
	if winnerIdx == -1 {
		// Fail closed: anything flagged but uncovered by a rule is denied.
		return RuleResult{
			Effective:  DecisionDeny,
			Applied:    "default-deny",
			Reason:     "无匹配规则，按默认拒绝处理",
			Considered: considered,
		}
	}
	w := &rules[winnerIdx]
	return RuleResult{
		Effective:  w.Decision,
		Applied:    w.ID,
		Reason:     w.Reason,
		Considered: considered,
	}
}

// higherPriority reports whether a should win over b. Higher Priority wins;
// on ties, deny beats allow (secure default).
func higherPriority(a, b *Rule) bool {
	if a.Priority != b.Priority {
		return a.Priority > b.Priority
	}
	if a.Decision == b.Decision {
		return false
	}
	return a.Decision == DecisionDeny
}
