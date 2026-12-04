package mapping

import "testing"

func TestNormalizeCaseAndDuplicateDirs(t *testing.T) {
	cases := map[string]string{
		"Docs/Images/Logo.PNG":   "docs/images/logo.png",
		"docs//images//logo.png": "docs/images/logo.png",
		"docs/docs/logo.png":     "docs/logo.png",
		"./docs/./logo.png":      "docs/logo.png",
		`docs\images\logo.png`:   "docs/images/logo.png",
		"a/b/../c.png":           "a/c.png",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestResolveRelativeAgainstPage(t *testing.T) {
	got := Resolve("../images/pic.png", "docs/guide/intro.md")
	if got != "docs/images/pic.png" {
		t.Errorf("Resolve relative = %q", got)
	}
	got = Resolve("pic.png#frag?x=1", "docs/a.md")
	if got != "docs/pic.png" {
		t.Errorf("Resolve with fragment = %q", got)
	}
}

func TestLookupIsCaseInsensitive(t *testing.T) {
	s := NewStore()
	if err := s.Set(Entry{Old: "Images/Logo.PNG", New: "assets/logo.png"}); err != nil {
		t.Fatal(err)
	}
	if m := s.Get("images/logo.png", "page.md"); m == nil || m.New != "assets/logo.png" {
		t.Fatalf("case-insensitive lookup failed: %+v", m)
	}
}

func TestConflictingTargetsHeldForConfirmation(t *testing.T) {
	s := NewStore()
	if err := s.Set(Entry{Old: "a/x.png", New: "assets/x.png"}); err != nil {
		t.Fatal(err)
	}
	err := s.Set(Entry{Old: "b/x.png", New: "Assets/X.PNG"})
	if err == nil {
		t.Fatal("expected conflict error")
	}
	pending := s.Pending()
	if len(pending) != 1 || len(pending[0].Olds) != 2 {
		t.Fatalf("pending = %+v", pending)
	}
	// The first mapping must remain; the conflicting one was not applied.
	if m := s.Get("b/x.png", ""); m != nil {
		t.Fatalf("conflicting mapping should not be applied, got %+v", m)
	}
	s.ConfirmTarget("assets/x.png", "a/x.png")
	if len(s.Pending()) != 0 {
		t.Fatal("conflict should be cleared after confirmation")
	}
}
