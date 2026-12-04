package main

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func renderForTest(t *testing.T, source string) renderResult {
	t.Helper()
	result, err := newFragmentCache(32).render(context.Background(), source)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	return result
}

func TestAllowedMarkdownStructures(t *testing.T) {
	source := "# Title\n\n- first\n- second\n\n| Name | Value |\n| :--- | ---: |\n| item | 42 |\n\n```go\nfmt.Println(\"safe\")\n```"
	result := renderForTest(t, source)
	for _, want := range []string{"<h1>Title</h1>", "<ul>", "<li>first</li>", "<table>", "<th", "<pre class=\"code-block\""} {
		if !strings.Contains(result.HTML, want) {
			t.Errorf("expected %q in rendered HTML:\n%s", want, result.HTML)
		}
	}
}

func TestMixedCaseRawHTMLAndEventsAreRemoved(t *testing.T) {
	source := "# Attack\n\n" +
		"<ScRiPt>window.__pwned = true</ScRiPt>\n\n" +
		"<IMG SRC=x OnErRoR=alert(1)>\n\n" +
		"<a HREF=\"JaVaScRiPt:alert(2)\" OnClick=\"alert(3)\">payload</a>"
	result := renderForTest(t, source)
	lower := strings.ToLower(result.HTML)
	for _, forbidden := range []string{"<script", "<img", "<a href=", "onerror", "onclick", "javascript:"} {
		if strings.Contains(lower, forbidden) {
			t.Errorf("forbidden token %q survived:\n%s", forbidden, result.HTML)
		}
	}
	if !strings.Contains(result.HTML, "payload") {
		t.Errorf("safe text content should remain: %s", result.HTML)
	}
	assertFindingKind(t, result, "script-tag")
	assertFindingKind(t, result, "event-attribute")
	assertFindingKind(t, result, "dangerous-url")
}

func TestEncodedDangerousURLsAreBlocked(t *testing.T) {
	source := "- [percent](javascript%3Aalert(1))\n" +
		"- [scheme](%6a%61%76%61%73%63%72%69%70%74%3Aalert(2))\n" +
		"- [entity](&#x6a;avascript:alert(3))\n" +
		"- [mixed](JaVaScRiPt:alert(4))\n" +
		"- [data](data:text/html;base64,PHNjcmlwdD5hbGVydCgxKTwvc2NyaXB0Pg==)\n" +
		"- [vb](vbscript:msgbox(1))\n" +
		"- [safe](https://example.com/docs)"
	result := renderForTest(t, source)
	if strings.Contains(strings.ToLower(result.HTML), `href="javascript`) ||
		strings.Contains(strings.ToLower(result.HTML), `href="data`) ||
		strings.Contains(strings.ToLower(result.HTML), `href="vbscript`) {
		t.Fatalf("dangerous href escaped sanitizer: %s", result.HTML)
	}
	if !strings.Contains(result.HTML, `<a class="safe-link" href="https://example.com/docs"`) {
		t.Fatalf("safe link should remain: %s", result.HTML)
	}
	if count := countFindings(result, "dangerous-url"); count < 6 {
		t.Fatalf("expected six blocked URLs, got %d: %s", count, result.HTML)
	}
}

func TestCodeFenceTagsRemainLiteralText(t *testing.T) {
	source := "```html\n<script>alert(1)</script>\n<img src=x onerror=alert(2)>\n```"
	result := renderForTest(t, source)
	if strings.Contains(strings.ToLower(result.HTML), "<script") ||
		strings.Contains(strings.ToLower(result.HTML), "<img") {
		t.Fatalf("code fence was interpreted as HTML: %s", result.HTML)
	}
	if !strings.Contains(result.HTML, "&lt;script&gt;alert(1)&lt;/script&gt;") {
		t.Fatalf("code fence tags should be escaped text: %s", result.HTML)
	}
}

func TestOriginalAndSanitizedSourcesAreBothRetained(t *testing.T) {
	source := "# Keep\n\n[Danger](javascript:alert(1))\n\nSafe paragraph."
	result := renderForTest(t, source)
	if result.SourceHash == "" {
		t.Fatal("source hash must be present")
	}
	if result.Sanitized != result.HTML {
		t.Fatal("sanitized source should be the exact preview HTML")
	}
	decoded := htmlUnescapeForTest(result.HTML)
	if !strings.Contains(decoded, "Safe paragraph.") {
		t.Fatalf("clean content missing: %s", result.HTML)
	}
	if !strings.Contains(source, "javascript:alert(1)") {
		t.Fatal("fixture sanity check failed")
	}
}

func TestOnlyChangedFragmentsAreRescanned(t *testing.T) {
	cache := newFragmentCache(16)
	first := "# Stable\n\nReusable paragraph.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n[Danger](javascript:alert(1))"
	if _, err := cache.render(context.Background(), first); err != nil {
		t.Fatal(err)
	}
	second := "# Stable\n\nReusable paragraph.\n\n| A | B |\n| --- | --- |\n| 1 | 2 |\n\n[Fixed](https://example.com)"
	result, err := cache.render(context.Background(), second)
	if err != nil {
		t.Fatal(err)
	}
	if result.ReusedBlocks != len(result.Fragments)-1 {
		t.Fatalf("expected all but one fragment reused, got %d reused of %d\n%s",
			result.ReusedBlocks, len(result.Fragments), result.HTML)
	}
	rescanned := 0
	for _, fragment := range result.Fragments {
		if fragment.Status == "rescanned" {
			rescanned++
		}
	}
	if rescanned != 1 {
		t.Fatalf("expected exactly one rescanned fragment, got %d", rescanned)
	}
}

func TestSanitizeURL(t *testing.T) {
	cases := []struct {
		input  string
		scheme string
		ok     bool
	}{
		{"https://example.com/a?b=1", "https", true},
		{"HTTP://example.com", "http", true},
		{"mailto:test@example.com", "mailto", true},
		{"#section", "fragment", true},
		{"javascript:alert(1)", "javascript", false},
		{"JaVaScRiPt:alert(1)", "javascript", false},
		{"%6a%61%76%61%73%63%72%69%70%74%3Aalert(1)", "javascript", false},
		{"%2525256a%25252561%25252576%25252561%25252573%25252563%25252572%25252569%25252570%25252574%2525253Aalert(1)", "javascript", false},
		{"data:text/html,<script>alert(1)</script>", "data", false},
		{"//example.com", "relative", false},
		{"../relative", "relative", false},
	}
	for _, tc := range cases {
		_, reason := sanitizeURL(tc.input)
		got := reason == ""
		if got != tc.ok {
			t.Errorf("sanitizeURL(%q) ok=%v reason=%q", tc.input, got, reason)
		}
	}
}

func TestPreviewAPIIncludesTraceAndBothSources(t *testing.T) {
	application := &app{fragments: newFragmentCache(16)}
	source := "# API\n\n<SCRIPT>alert(1)</SCRIPT>\n\nSafe."
	payload, _ := json.Marshal(previewRequest{Source: source, Revision: "test-revision"})
	request := httptest.NewRequest(http.MethodPost, "/api/preview", bytes.NewReader(payload))
	request.Header.Set("Content-Type", "application/json")
	request = request.WithContext(context.WithValue(request.Context(), requestIDKey{}, "test-request"))
	recorder := httptest.NewRecorder()
	application.handlePreview(recorder, request)

	if recorder.Code != http.StatusOK {
		t.Fatalf("status %d body %s", recorder.Code, recorder.Body.String())
	}
	var response previewResponse
	if err := json.Unmarshal(recorder.Body.Bytes(), &response); err != nil {
		t.Fatal(err)
	}
	if response.RequestID != "test-request" || response.Revision != "test-revision" {
		t.Fatalf("unexpected trace fields: %+v", response)
	}
	if response.Sources.Original != source || response.Sources.Sanitized != response.HTML {
		t.Fatal("both original and sanitized sources must be retained")
	}
	if response.Proxy.Endpoint != "/api/preview" || response.Proxy.TimeoutMS != proxyTimeout.Milliseconds() {
		t.Fatalf("proxy diagnostics missing: %+v", response.Proxy)
	}
	if strings.Contains(strings.ToLower(response.HTML), "<script") {
		t.Fatal("script escaped sanitizer")
	}
}

func assertFindingKind(t *testing.T, result renderResult, kind string) {
	t.Helper()
	if countFindings(result, kind) == 0 {
		t.Fatalf("expected finding kind %q in %+v", kind, result.Findings)
	}
}

func countFindings(result renderResult, kind string) int {
	count := 0
	for _, finding := range result.Findings {
		if finding.Kind == kind {
			count++
		}
	}
	return count
}

func htmlUnescapeForTest(value string) string {
	replacer := strings.NewReplacer(
		"&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&amp;", "&",
	)
	return replacer.Replace(value)
}
