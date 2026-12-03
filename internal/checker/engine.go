package checker

import (
	"regexp"
	"strings"
	"time"

	"pubcheck/internal/domain"
)

// RuleVersion is bumped whenever a rule changes, making rule changes
// observable in repeated test output.
const RuleVersion = "rules-1.0.0"

var (
	urlPattern       = regexp.MustCompile(`https?://[^\s<>"'，。；、）)]+`)
	emailPattern     = regexp.MustCompile(`[a-zA-Z0-9._%+\-]+@[a-zA-Z0-9.\-]+\.[a-zA-Z]{2,}`)
	phonePattern     = regexp.MustCompile(`1[3-9]\d{9}`)
	idCardPattern    = regexp.MustCompile(`\d{17}[\dXx]`)
	secretPattern    = regexp.MustCompile(`(?i)(token|secret|api[_-]?key|password)\s*[:=]\s*['"]?[A-Za-z0-9._\-]{6,}`)
	versionPattern   = regexp.MustCompile(`^v?\d+\.\d+\.\d+$`)
	copyrightMarkers = []string{
		"©", "copyright", "all rights reserved", "licensed under",
		"cc-by", "mit license", "apache license", "著作权", "版权",
	}
)

type Clock func() time.Time

type Engine struct {
	now Clock
}

func New(now Clock) *Engine {
	if now == nil {
		now = time.Now
	}
	return &Engine{now: now}
}

// Run executes one check type against a document and returns fresh checks.
// IDs are deterministic so repeated runs are directly comparable in tests.
func (e *Engine) Run(doc *domain.Document, checkType string) []domain.Check {
	switch checkType {
	case domain.CheckCopyright:
		return e.copyrightChecks(doc)
	case domain.CheckLink:
		return e.linkChecks(doc)
	case domain.CheckSensitive:
		return e.sensitiveChecks(doc)
	case domain.CheckReleaseNote:
		return e.releaseNoteChecks(doc)
	default:
		return nil
	}
}

func (e *Engine) newCheck(doc *domain.Document, checkType string, loc domain.Location, findings []domain.Finding, fp string) domain.Check {
	status := domain.StatusPassed
	for _, finding := range findings {
		if finding.Severity == "error" {
			status = domain.StatusFailed
			break
		}
	}
	return domain.Check{
		ID:                 domain.CheckID(doc.ID, checkType, loc),
		DocID:              doc.ID,
		Type:               checkType,
		Status:             status,
		Location:           loc,
		Findings:           findings,
		RuleVersion:        RuleVersion,
		ContentFingerprint: fp,
		CheckedAt:          e.now().UTC(),
	}
}

func blockLocation(block domain.Block) domain.Location {
	return domain.Location{
		BlockID:   block.ID,
		BlockKind: block.Kind,
		Label:     block.Label,
	}
}

func (e *Engine) copyrightChecks(doc *domain.Document) []domain.Check {
	var checks []domain.Check
	for _, block := range doc.Blocks {
		if block.Kind != "body" {
			continue
		}
		loc := blockLocation(block)
		lower := strings.ToLower(block.Content)
		var findings []domain.Finding
		matched := ""
		for _, marker := range copyrightMarkers {
			if idx := strings.Index(lower, marker); idx >= 0 {
				matched = marker
				loc.Offset = idx
				loc.Length = len(marker)
				break
			}
		}
		if matched == "" {
			findings = append(findings, domain.Finding{
				Code:     "copyright.basis-missing",
				Severity: "error",
				Message:  "block lacks a copyright or license basis",
				Location: loc,
			})
		} else {
			findings = append(findings, domain.Finding{
				Code:     "copyright.basis-found",
				Severity: "info",
				Message:  "copyright or license marker present",
				Location: loc,
				Evidence: matched,
			})
		}
		checks = append(checks, e.newCheck(doc, domain.CheckCopyright, loc, findings, block.Fingerprint))
	}
	return checks
}
