// Package scanner implements fully local, offline security checks for
// email HTML templates. It never performs network access.
package scanner

import "fmt"

// Category groups template findings into the five required check families.
type Category string

const (
	CategoryScript       Category = "script"        // scripts / event handlers / javascript:
	CategoryForm         Category = "form"          // form tags and executable controls
	CategoryDangerousCSS Category = "dangerous_css" // dangerous style declarations
	CategoryExternal     Category = "external_link" // external links / remote resources
	CategoryTracking     Category = "tracking"      // invisible tracking content
)

// Severity levels for findings.
type Severity string

const (
	SeverityHigh   Severity = "high"
	SeverityMedium Severity = "medium"
	SeverityLow    Severity = "low"
)

// Decision is the effective outcome of rule evaluation.
type Decision string

const (
	DecisionDeny  Decision = "deny"  // block / neutralize
	DecisionAllow Decision = "allow" // explicitly allowed
)

// Action describes how a replacement suggestion is applied.
type Action string

const (
	ActionRemoveTag      Action = "remove_tag"      // remove the whole element
	ActionRemoveAttr     Action = "remove_attr"     // remove a single attribute
	ActionNeutralizeTag  Action = "neutralize_tag"  // rewrite tag so it cannot execute
	ActionRemoveDecl     Action = "remove_decl"     // remove one CSS declaration
	ActionRewriteURL     Action = "rewrite_url"     // replace external URL with a placeholder
	ActionRemoveContents Action = "remove_contents" // empty the element body
)

// Rule is a single allow/deny rule. When several rules match the same
// signal, the rule with the higher Priority wins; on equal priority deny
// wins over allow so security defaults stay conservative.
type Rule struct {
	ID       string
	Decision Decision
	Priority int
	Reason   string
	// Matches reports whether the rule applies to an issue candidate.
	Matches func(candidate *Issue) bool
}

// RuleResult records the final decision for a matched issue, including the
// conflicting rules that were considered so the UI can explain the result.
type RuleResult struct {
	Effective  Decision  `json:"effective"`
	Applied    string    `json:"applied_rule"`
	Reason     string    `json:"reason"`
	Considered []RuleRef `json:"considered_rules"`
}

// RuleRef is a compact, JSON-safe reference to a rule involved in a conflict.
type RuleRef struct {
	ID       string   `json:"id"`
	Decision Decision `json:"decision"`
	Priority int      `json:"priority"`
}

// Issue is a single finding. Offsets are byte offsets into the source.
type Issue struct {
	ID          int      `json:"id"`
	Category    Category `json:"category"`
	Severity    Severity `json:"severity"`
	Line        int      `json:"line"`
	Start       int      `json:"-"`
	End         int      `json:"-"`
	Title       string   `json:"title"`
	Snippet     string   `json:"snippet"`
	Action      Action   `json:"action"`
	Replacement string   `json:"replacement"`
	Suggestion  string   `json:"suggestion"`
	// Rules carries the rule-conflict resolution result, set by the scanner.
	Rules *RuleResult `json:"rule_result,omitempty"`
}

// Report is the result of a local scan.
type Report struct {
	Total      int              `json:"total_issues"`
	ByCategory map[Category]int `json:"categories"`
	Issues     []Issue          `json:"issues"`
	// ExternalResources counts only remote resource/link references,
	// distinct from invisible tracking content.
	ExternalResources int `json:"external_resources"`
	TrackingPixels    int `json:"invisible_tracking"`
}

func (r *Report) countByCategory() {
	r.ByCategory = map[Category]int{}
	for _, is := range r.Issues {
		r.ByCategory[is.Category]++
		switch is.Category {
		case CategoryExternal:
			r.ExternalResources++
		case CategoryTracking:
			r.TrackingPixels++
		}
	}
}

// Count returns the number of issues of a given category.
func (r *Report) Count(c Category) int { return r.ByCategory[c] }

func lineAt(src []byte, offset int) int {
	line := 1
	for i := 0; i < offset && i < len(src); i++ {
		if src[i] == '\n' {
			line++
		}
	}
	return line
}

func snippetOf(src []byte, start, end int) string {
	const maxSnippet = 160
	if end > len(src) {
		end = len(src)
	}
	s := string(src[start:end])
	if len(s) > maxSnippet {
		s = s[:maxSnippet] + "..."
	}
	return s
}

func (i Issue) String() string {
	return fmt.Sprintf("#%d [%s/%s] line %d: %s", i.ID, i.Category, i.Severity, i.Line, i.Title)
}
