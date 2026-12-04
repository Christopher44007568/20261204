package pack

import (
	"regexp"
	"strings"
)

// Link is one reference from a page to another pack item (or to an
// external URL, which the rewriter always leaves untouched).
type Link struct {
	Page     string `json:"page"`     // page that contains the link
	Raw      string `json:"raw"`      // link target exactly as written
	Attr     string `json:"attr"`     // href | src | markdown
	Offset   int    `json:"offset"`   // byte offset of Raw inside the page content
	External bool   `json:"external"` // http(s)://, mailto:, data:, ...
}

var (
	htmlAttrRe = regexp.MustCompile(`(?i)\b(href|src)\s*=\s*["']([^"']+)["']`)
	mdLinkRe   = regexp.MustCompile(`!?\[[^\]]*\]\(([^)\s]+)[^)]*\)`)
)

// ExtractLinks finds all links in page content. Positions are byte offsets
// so rewrites can be applied without re-parsing.
func ExtractLinks(pagePath string, content []byte) []Link {
	var out []Link
	for _, m := range htmlAttrRe.FindAllSubmatchIndex(content, -1) {
		raw := string(content[m[4]:m[5]])
		out = append(out, Link{
			Page:     pagePath,
			Raw:      raw,
			Attr:     strings.ToLower(string(content[m[2]:m[3]])),
			Offset:   m[4],
			External: isExternal(raw),
		})
	}
	for _, m := range mdLinkRe.FindAllSubmatchIndex(content, -1) {
		raw := string(content[m[2]:m[3]])
		out = append(out, Link{
			Page:     pagePath,
			Raw:      raw,
			Attr:     "markdown",
			Offset:   m[2],
			External: isExternal(raw),
		})
	}
	return out
}

func isExternal(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	for _, prefix := range []string{"http://", "https://", "mailto:", "data:", "tel:", "javascript:", "//"} {
		if strings.HasPrefix(lower, prefix) {
			return true
		}
	}
	return false
}

// ReplaceAt returns content with the link at offset replaced by newTarget.
// It verifies the old value still matches, so stale plans fail loudly
// instead of corrupting the page.
func ReplaceAt(content []byte, l Link, newTarget string) ([]byte, error) {
	if l.Offset < 0 || l.Offset+len(l.Raw) > len(content) {
		return nil, errStale(l)
	}
	if string(content[l.Offset:l.Offset+len(l.Raw)]) != l.Raw {
		return nil, errStale(l)
	}
	out := make([]byte, 0, len(content)-len(l.Raw)+len(newTarget))
	out = append(out, content[:l.Offset]...)
	out = append(out, newTarget...)
	out = append(out, content[l.Offset+len(l.Raw):]...)
	return out, nil
}

type staleError struct{ link Link }

func (e *staleError) Error() string {
	return "pack: stale link reference at " + e.link.Page
}

func errStale(l Link) error { return &staleError{link: l} }
