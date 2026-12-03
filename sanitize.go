package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"html"
	"regexp"
	"strings"
	"time"
)

// flakyMarker in content simulates a slow upstream fetch: the first
// sanitize attempt for that content times out, a retry succeeds.
const flakyMarker = "data-flaky"

var (
	reScript   = regexp.MustCompile(`(?is)<\s*script[^>]*>.*?<\s*/\s*script\s*>`)
	reEvent    = regexp.MustCompile(`(?i)\s+on[a-z]+\s*=\s*("[^"]*"|'[^']*'|[^\s>]+)`)
	reJSURL    = regexp.MustCompile(`(?i)((?:href|src|xlink:href)\s*=\s*["']?)\s*javascript:[^"'>\s]*`)
	reMDImage  = regexp.MustCompile(`!\[([^\]]*)\]\(([^)]*)\)`)
	reMDLink   = regexp.MustCompile(`\[([^\]]+)\]\(([^)]*)\)`)
	reMDHeader = regexp.MustCompile(`(?m)^(#{1,6})\s+(.*)$`)
)

// Sanitizer cleans untrusted content per type with a per-task timeout.
type Sanitizer struct {
	Timeout    time.Duration
	FlakyDelay time.Duration
	flakyHook  func(hash string) bool
}

func NewSanitizer(timeout, flakyDelay time.Duration, hook func(string) bool) *Sanitizer {
	return &Sanitizer{Timeout: timeout, FlakyDelay: flakyDelay, flakyHook: hook}
}

func contentHash(raw string) string {
	sum := sha256.Sum256([]byte(raw))
	return hex.EncodeToString(sum[:])
}

// Sanitize cleans one task's content. The context carries the per-task
// timeout; a slow upstream produces a timeout failure for this task only.
func (s *Sanitizer) Sanitize(ctx context.Context, ctype ContentType, raw string) (string, error) {
	if strings.Contains(raw, flakyMarker) && s.flakyHook != nil && s.flakyHook(contentHash(raw)) {
		select {
		case <-time.After(s.FlakyDelay):
		case <-ctx.Done():
			return "", fmt.Errorf("sanitize timeout: %w", ctx.Err())
		}
	}
	switch ctype {
	case ContentHTML, ContentSVG:
		return sanitizeMarkup(raw), nil
	case ContentMarkdown:
		return sanitizeMarkdown(raw), nil
	default:
		return "", fmt.Errorf("unsupported content type: %q", ctype)
	}
}

// sanitizeMarkup strips scripts, inline event handlers and javascript: URLs.
func sanitizeMarkup(raw string) string {
	out := reScript.ReplaceAllString(raw, "")
	out = reEvent.ReplaceAllString(out, "")
	out = reJSURL.ReplaceAllString(out, `$1#`)
	return out
}

// sanitizeMarkdown renders a small safe subset of Markdown to HTML.
func sanitizeMarkdown(raw string) string {
	esc := html.EscapeString(raw)
	esc = reMDHeader.ReplaceAllStringFunc(esc, func(line string) string {
		m := reMDHeader.FindStringSubmatch(line)
		level := len(m[1])
		return fmt.Sprintf("<h%d>%s</h%d>", level, m[2], level)
	})
	esc = reMDImage.ReplaceAllString(esc, `<img alt="$1" src="$2">`)
	esc = reMDLink.ReplaceAllString(esc, `<a href="$2" rel="nofollow noopener">$1</a>`)
	esc = strings.ReplaceAll(esc, "\n", "<br>\n")
	return sanitizeMarkup(esc)
}
