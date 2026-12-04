package preview

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"linkrewriter/internal/engine"
	"linkrewriter/internal/mapping"
	"linkrewriter/internal/pack"
)

func setup(t *testing.T) (*Server, *pack.Pack, *engine.Report) {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"index.html":      `<a href="docs/guide.html">g</a><a href="missing.html">m</a>`,
		"docs/guide.html": `<a href="../index.html">home</a>`,
		"new/guide.html":  `<p>rewritten target</p>`,
	}
	for rel, content := range files {
		full := filepath.Join(root, filepath.FromSlash(rel))
		if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(full, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	p, err := pack.Load(root)
	if err != nil {
		t.Fatal(err)
	}
	store := mapping.NewStore()
	if err := store.Set(mapping.Entry{ID: "m1", Old: "docs/guide.html", New: "new/guide.html"}); err != nil {
		t.Fatal(err)
	}
	eng := engine.New(p, store, nil, nil)
	report, err := eng.Run("test")
	if err != nil {
		t.Fatal(err)
	}
	srv, err := New(eng, p, report)
	if err != nil {
		t.Fatal(err)
	}
	srv.Start()
	t.Cleanup(func() { srv.Close() })
	return srv, p, report
}

func TestPreviewServesOverlayOnLoopback(t *testing.T) {
	srv, _, _ := setup(t)
	if !strings.HasPrefix(srv.URL(), "http://127.0.0.1:") {
		t.Fatalf("preview must bind loopback, got %s", srv.URL())
	}
	resp, err := http.Get(srv.URL() + "/index.html")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "new/guide.html") {
		t.Fatalf("overlay not served: %s", body)
	}
}

func TestManifestShowsUnmappedWithoutCreatingFiles(t *testing.T) {
	srv, p, report := setup(t)
	resp, err := http.Get(srv.URL() + "/__manifest")
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(resp.Body)
	if !strings.Contains(string(body), "missing.html") {
		t.Fatal("unmapped link not visible in preview manifest")
	}
	var missingFound bool
	for _, u := range report.Unmapped {
		if u.Raw == "missing.html" {
			missingFound = true
		}
	}
	if !missingFound {
		t.Fatalf("unmapped = %+v", report.Unmapped)
	}
	// The unmapped target must not have been generated on disk.
	if p.Exists("missing.html") {
		t.Fatal("preview must not generate files for unmapped links")
	}
	if _, err := os.Stat(filepath.Join(p.Root, "missing.html")); !os.IsNotExist(err) {
		t.Fatal("unmapped target file must not exist")
	}
	// And the preview 404s for it instead of inventing content.
	resp2, err := http.Get(srv.URL() + "/missing.html")
	if err != nil {
		t.Fatal(err)
	}
	resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("unmapped target status = %d", resp2.StatusCode)
	}
}

func TestCheckVerifiesJumps(t *testing.T) {
	srv, _, _ := setup(t)
	results := srv.Check()
	var broken, ok int
	for _, r := range results {
		if r.OK {
			ok++
		} else {
			broken++
			if r.Target != "missing.html" {
				t.Fatalf("unexpected broken link: %+v", r)
			}
		}
	}
	if ok == 0 || broken != 1 {
		t.Fatalf("check results = %+v", results)
	}
}
