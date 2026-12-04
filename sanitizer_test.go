package main

import (
	"strings"
	"testing"
)

func TestInspectRemovesActiveAndExternalContent(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 800 600">
  <script>fetch("https://evil.test")</script>
  <rect width="100" height="100" fill="red" onload="alert(1)" onclick="steal()"/>
  <image xlink:href="https://evil.test/pixel.png" width="10" height="10"/>
  <style>@import url("https://evil.test/font.css"); .x { fill: url(https://evil.test/paint.svg); }</style>
  <circle cx="300" cy="300" r="50" fill="blue"/>
</svg>`
	result := InspectSVG("malicious.svg", []byte(input))
	if !result.Confirmed {
		t.Fatalf("expected confirmed inspection, got error %q", result.Error)
	}
	if strings.Contains(strings.ToLower(result.SanitizedSVG), "<script") {
		t.Fatal("script element survived")
	}
	if strings.Contains(strings.ToLower(result.SanitizedSVG), "onload") ||
		strings.Contains(strings.ToLower(result.SanitizedSVG), "onclick") {
		t.Fatal("event handler survived")
	}
	if strings.Contains(result.SanitizedSVG, "evil.test") {
		t.Fatal("external resource survived")
	}
	if !strings.Contains(result.SanitizedSVG, `<circle`) {
		t.Fatal("safe geometry was not retained")
	}
	if result.Viewport.Width != 800 || result.Viewport.Height != 600 {
		t.Fatalf("unexpected viewport: %+v", result.Viewport)
	}
	expected := map[string]bool{
		"scripts": false, "events": false, "external-images": false,
		"external-fonts": false,
	}
	for _, check := range result.Checks {
		if _, ok := expected[check.Key]; ok {
			expected[check.Key] = check.IssueCount > 0
		}
	}
	for key, found := range expected {
		if !found {
			t.Errorf("check %s did not record a finding", key)
		}
	}
}

func TestInspectRejectsNonSVG(t *testing.T) {
	result := InspectSVG("not.svg", []byte(`<html><body>hello</body></html>`))
	if result.Confirmed {
		t.Fatal("non-SVG document was confirmed")
	}
	if result.SanitizedSVG != "" {
		t.Fatal("partial non-SVG document was exported")
	}
}

func TestInspectKeepsInternalReferencesAndDataRaster(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 100 100">
  <defs><linearGradient id="g"><stop offset="0" stop-color="#fff"/></linearGradient></defs>
  <rect fill="url(#g)" width="50" height="50"/>
  <image href="data:image/png;base64,iVBORw0KGgo=" width="10" height="10"/>
</svg>`
	result := InspectSVG("safe.svg", []byte(input))
	if !result.Confirmed {
		t.Fatalf("safe SVG not confirmed: %s", result.Error)
	}
	if !strings.Contains(result.SanitizedSVG, "url(#g)") || !strings.Contains(result.SanitizedSVG, "data:image/png") {
		t.Fatalf("safe references were removed: %s", result.SanitizedSVG)
	}
}

func TestMalformedInputKeepsCollectedDetails(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg"><script>x</script><rect onclick="x()"`
	result := InspectSVG("broken.svg", []byte(input))
	if result.Confirmed {
		t.Fatal("malformed SVG was confirmed")
	}
	if len(result.Findings) == 0 {
		t.Fatal("collected findings were discarded")
	}
	for _, check := range result.Checks {
		if check.Status != "failed" {
			t.Fatalf("expected failed check, got %+v", check)
		}
	}
}

func TestInspectRemovesExternalStylesLinksAndSVGDataImages(t *testing.T) {
	input := `<svg xmlns="http://www.w3.org/2000/svg" xmlns:xlink="http://www.w3.org/1999/xlink" viewBox="0 0 100 100" xml:base="https://evil.test/">
  <rect width="20" height="20" style="fill:url(https://evil.test/paint.svg);background-image:url(https://evil.test/bg.png)"/>
  <image xlink:href="data:image/svg+xml,&lt;svg onload=alert(1)&gt;" width="20" height="20"/>
  <a href="https://evil.test/phish"><text x="10" y="30">click</text></a>
  <circle cx="50" cy="50" r="10" fill="#c9f268"/>
</svg>`
	result := InspectSVG("external.svg", []byte(input))
	if !result.Confirmed {
		t.Fatalf("expected confirmed result: %s", result.Error)
	}
	if strings.Contains(result.SanitizedSVG, "evil.test") || strings.Contains(result.SanitizedSVG, "data:image/svg") {
		t.Fatalf("unsafe external content survived: %s", result.SanitizedSVG)
	}
	if strings.Contains(result.SanitizedSVG, "xml:base") {
		t.Fatal("xml:base survived")
	}
	if !strings.Contains(result.SanitizedSVG, "circle") {
		t.Fatal("safe node was removed")
	}
}
