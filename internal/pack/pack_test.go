package pack

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func loadRepoPack(t *testing.T) *Pack {
	t.Helper()
	p, err := Load(filepath.Join("..", "..", "pack"))
	if err != nil {
		t.Fatalf("Load repo pack: %v", err)
	}
	return p
}

func TestLoadRepoPackMapping(t *testing.T) {
	p := loadRepoPack(t)
	if p.Manifest.ID != "reader-handbook" {
		t.Fatalf("unexpected pack id %q", p.Manifest.ID)
	}
	if len(p.OrderedPages()) != 6 {
		t.Fatalf("expected 6 pages, got %d", len(p.OrderedPages()))
	}
	if p.OrderedPages()[0].ID != "home" {
		t.Fatalf("pages must be ordered, first=%s", p.OrderedPages()[0].ID)
	}

	home, ok := p.Page("home")
	if !ok || home.Logical != "pages/home.html" {
		t.Fatalf("home page mapping wrong: %+v ok=%v", home, ok)
	}
	target, ok := p.Resolve("pages/home.html")
	if !ok || !target.Exists || !target.IsHTML || target.PageID != "home" {
		t.Fatalf("home target wrong: %+v ok=%v", target, ok)
	}
	if !strings.HasSuffix(target.Disk, filepath.Join("content", "01-home.html")) {
		t.Fatalf("home must map to renamed content file, got %s", target.Disk)
	}

	css, ok := p.Resolve("assets/reader.css")
	if !ok || !css.Exists {
		t.Fatalf("css mapping missing: %+v", css)
	}
	if !strings.HasSuffix(css.Disk, filepath.Join("assets", "reader.v1.css")) {
		t.Fatalf("logical css must map to reader.v1.css, got %s", css.Disk)
	}

	missing, ok := p.Page("missing")
	if !ok {
		t.Fatal("missing fixture page must be declared")
	}
	mt, _ := p.Resolve(missing.Logical)
	if mt.Exists {
		t.Fatal("missing fixture target must not exist on disk")
	}
}

func TestNormalizeLogicalRejectsTraversal(t *testing.T) {
	cases := map[string]string{
		"pages/../pack.json": "pack.json", // cleaned, still a logical key (not mapped)
		"/etc/passwd":        "etc/passwd",
		"assets//./x.css":    "assets/x.css",
		"a/../../b":          "b",
		`assets\..\x.css`:    "x.css",
	}
	for in, want := range cases {
		if got := NormalizeLogical(in); got != want {
			t.Errorf("NormalizeLogical(%q)=%q want %q", in, got, want)
		}
	}
}

func TestResolveUnmappedAndTraversal(t *testing.T) {
	p := loadRepoPack(t)
	if _, ok := p.Resolve("../../etc/passwd"); ok {
		t.Fatal("traversal key must not resolve through the mapping allowlist")
	}
	if _, ok := p.Resolve("assets/does-not-exist.css"); ok {
		t.Fatal("unmapped asset must not resolve")
	}
}

func TestLocalVerdictAvailableAndMissing(t *testing.T) {
	p := loadRepoPack(t)
	ok, err := p.LocalVerdict("late")
	if err != nil {
		t.Fatal(err)
	}
	if ok.Status != "available" || ok.SHA256 == "" || ok.Bytes <= 0 {
		t.Fatalf("late verdict should be available with fingerprint: %+v", ok)
	}
	if !strings.Contains(ok.Reason, "映射命中") {
		t.Fatalf("reason must explain mapping hit: %s", ok.Reason)
	}
	miss, err := p.LocalVerdict("missing")
	if err != nil {
		t.Fatal(err)
	}
	if miss.Status != "missing" || !strings.Contains(miss.Reason, "不存在") {
		t.Fatalf("missing verdict wrong: %+v", miss)
	}
	if _, err := p.LocalVerdict("nope"); err == nil {
		t.Fatal("unknown page must error")
	}
}

func TestLoadRejectsAbsoluteMapping(t *testing.T) {
	dir := t.TempDir()
	manifest := `{"schema":"offline-pack/v1","id":"x","title":"x","version":"1",
      "pages":[{"id":"a","title":"A","logical":"pages/a.html","file":"/etc/passwd","order":1}],
      "assets":{}}`
	if err := writeFile(filepath.Join(dir, "pack.json"), []byte(manifest)); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(dir); err == nil {
		t.Fatal("absolute mapped file must be rejected")
	}
}

func writeFile(name string, data []byte) error {
	return os.WriteFile(name, data, 0o644)
}
