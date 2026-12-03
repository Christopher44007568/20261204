package main

import "testing"

func TestSanitizeExtractsAllowlisted(t *testing.T) {
	vars, rejected, _ := SanitizeCSS(":root { --color-primary: #fff; --space-md: 16px; }")
	if len(vars) != 2 || len(rejected) != 0 {
		t.Fatalf("got %d vars, %d rejected", len(vars), len(rejected))
	}
	if vars[0].Kind != "color" || vars[1].Kind != "spacing" {
		t.Fatalf("wrong kinds: %+v", vars)
	}
}

func TestSanitizeRejectsDangerous(t *testing.T) {
	cases := []string{
		"--color-a: url(https://evil.example/x.css)",
		"--color-a: expression(alert(1))",
		"--color-a: javascript:alert(1)",
		"--color-a: \\75 rl(https://evil)", // escaped "url"
		"--color-a: \\65 xpression(alert(1))",
	}
	for _, css := range cases {
		vars, rejected, _ := SanitizeCSS(css)
		if len(vars) != 0 {
			t.Errorf("dangerous value accepted: %s", css)
		}
		if len(rejected) == 0 {
			t.Errorf("expected rejection for: %s", css)
		}
	}
}

func TestDangerousPropertyIgnoredWithWarning(t *testing.T) {
	vars, _, warnings := SanitizeCSS("--color-ok: red; behavior: url(x.htc); -moz-binding: url-x")
	if len(vars) != 1 {
		t.Fatalf("got %+v", vars)
	}
	if len(warnings) != 2 {
		t.Fatalf("expected 2 warnings, got %v", warnings)
	}
}

func TestSanitizeRejectsNonAllowlistedNames(t *testing.T) {
	vars, rejected, _ := SanitizeCSS("--evil-x: 1px; --color-ok: red;")
	if len(vars) != 1 || vars[0].Name != "--color-ok" {
		t.Fatalf("got %+v", vars)
	}
	if len(rejected) != 1 || rejected[0].Name != "--evil-x" {
		t.Fatalf("got %+v", rejected)
	}
}

func TestCommentsCannotSmuggle(t *testing.T) {
	vars, _, _ := SanitizeCSS("--color-a: #fff /* x */; --color-b: red;/* unterminated url( http://x")
	if len(vars) != 2 {
		t.Fatalf("got %+v", vars)
	}
}

func TestDecodeEscapes(t *testing.T) {
	if got := decodeEscapes("\\75 rl(\\68 ttps://x)"); got != "url(https://x)" {
		t.Fatalf("got %q", got)
	}
}
