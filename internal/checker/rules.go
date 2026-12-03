package checker

import (
	"net/url"
	"regexp"
	"strings"
	"time"

	"pubcheck/internal/domain"
)

func (e *Engine) linkChecks(doc *domain.Document) []domain.Check {
	var checks []domain.Check
	for _, block := range doc.Blocks {
		matches := urlPattern.FindAllStringIndex(block.Content, -1)
		if len(matches) == 0 {
			continue
		}
		loc := blockLocation(block)
		var findings []domain.Finding
		for _, span := range matches {
			start, end := span[0], span[1]
			raw := block.Content[start:end]
			itemLoc := loc
			itemLoc.Offset = start
			itemLoc.Length = end - start
			parsed, err := url.Parse(raw)
			if err != nil || (parsed.Scheme != "http" && parsed.Scheme != "https") ||
				parsed.Host == "" || !strings.Contains(parsed.Host, ".") {
				findings = append(findings, domain.Finding{
					Code: "link.malformed", Severity: "error",
					Message:  "link is not a well-formed http(s) URL",
					Location: itemLoc, Evidence: raw,
				})
				continue
			}
			findings = append(findings, domain.Finding{
				Code: "link.valid", Severity: "info",
				Message:  "link is syntactically valid and ready for reachability check",
				Location: itemLoc, Evidence: raw,
			})
		}
		checks = append(checks, e.newCheck(doc, domain.CheckLink, loc, findings, block.Fingerprint))
	}
	return checks
}

func (e *Engine) sensitiveChecks(doc *domain.Document) []domain.Check {
	type rule struct {
		code    string
		pattern *regexp.Regexp
		message string
	}
	rules := []rule{
		{"sensitive.email", emailPattern, "email address detected"},
		{"sensitive.phone", phonePattern, "phone number detected"},
		{"sensitive.id-card", idCardPattern, "identity card number detected"},
		{"sensitive.secret", secretPattern, "possible credential or secret detected"},
	}
	var checks []domain.Check
	for _, block := range doc.Blocks {
		loc := blockLocation(block)
		var findings []domain.Finding
		for _, current := range rules {
			for _, span := range current.pattern.FindAllStringIndex(block.Content, -1) {
				itemLoc := loc
				itemLoc.Offset = span[0]
				itemLoc.Length = span[1] - span[0]
				findings = append(findings, domain.Finding{
					Code: current.code, Severity: "error",
					Message: current.message, Location: itemLoc,
					Evidence: block.Content[span[0]:span[1]],
				})
			}
		}
		if len(findings) == 0 {
			findings = append(findings, domain.Finding{
				Code: "sensitive.clean", Severity: "info",
				Message:  "no sensitive information detected",
				Location: loc,
			})
		}
		checks = append(checks, e.newCheck(doc, domain.CheckSensitive, loc, findings, block.Fingerprint))
	}
	return checks
}

func parseDate(value string) (time.Time, error) {
	return time.Parse("2006-01-02", strings.TrimSpace(value))
}

func (e *Engine) releaseNoteChecks(doc *domain.Document) []domain.Check {
	note := doc.ReleaseNote
	loc := domain.Location{
		BlockID:   "release-note",
		BlockKind: "release-note",
		Label:     "version note",
	}
	var findings []domain.Finding
	if !versionPattern.MatchString(note.Version) {
		findings = append(findings, domain.Finding{
			Code: "release.version-format", Severity: "error",
			Message:  "version must follow semver, e.g. 1.2.0",
			Location: loc, Evidence: note.Version,
		})
	}
	if _, err := parseDate(note.Date); err != nil {
		findings = append(findings, domain.Finding{
			Code: "release.date-format", Severity: "error",
			Message:  "date must use YYYY-MM-DD",
			Location: loc, Evidence: note.Date,
		})
	}
	if len(strings.TrimSpace(note.Summary)) < 10 {
		findings = append(findings, domain.Finding{
			Code: "release.summary-length", Severity: "error",
			Message:  "summary must contain at least 10 characters",
			Location: loc, Evidence: note.Summary,
		})
	}
	if len(findings) == 0 {
		findings = append(findings, domain.Finding{
			Code: "release.complete", Severity: "info",
			Message:  "version note is complete",
			Location: loc,
		})
	}
	check := e.newCheck(doc, domain.CheckReleaseNote, loc, findings, note.Digest)
	return []domain.Check{check}
}
