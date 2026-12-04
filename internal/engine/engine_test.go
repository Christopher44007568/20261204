package engine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"linkrewriter/internal/mapping"
	"linkrewriter/internal/pack"
)

func fixturePack(t *testing.T) *pack.Pack {
	t.Helper()
	root := t.TempDir()
	files := map[string]string{
		"index.html":      `<a href="Docs/Guide.html">guide</a><img src="images/logo.png"><a href="missing.html">?</a>`,
		"docs/guide.md":   `[back](../index.html) [att](../files/spec.pdf)`,
		"images/logo.png": "png",
		"files/spec.pdf":  "pdf",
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
	return p
}

func TestRunRewritesAndManifest(t *testing.T) {
	p := fixturePack(t)
	store := mapping.NewStore()
	mustSet(t, store, mapping.Entry{ID: "m1", Old: "docs/guide.html", New: "new/guide.html", Source: "test"})
	mustSet(t, store, mapping.Entry{ID: "m2", Old: "images/logo.png", New: "assets/logo.png", Source: "test"})
	mustSet(t, store, mapping.Entry{ID: "m3", Old: "files/spec.pdf", New: "assets/spec.pdf", Source: "test"})

	eng := New(p, store, nil, nil)
	report, err := eng.Run("test")
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Rewrites) != 3 {
		t.Fatalf("rewrites = %+v", report.Rewrites)
	}
	// Case-insensitive match: "Docs/Guide.html" -> m1.
	var found bool
	for _, r := range report.Rewrites {
		if r.Old == "Docs/Guide.html" && r.New == "new/guide.html" && r.MappingID == "m1" {
			found = true
		}
	}
	if !found {
		t.Fatal("case-insensitive rewrite with provenance missing")
	}
	// Unmapped links go to the manifest and stay in the content.
	var missingFound bool
	for _, u := range report.Unmapped {
		if u.Raw == "missing.html" && u.Page == "index.html" {
			missingFound = true
		}
	}
	if !missingFound {
		t.Fatalf("unmapped = %+v", report.Unmapped)
	}
	if !strings.Contains(string(eng.Overlay("index.html")), `href="missing.html"`) {
		t.Fatal("unmapped link must not be deleted from content")
	}
	// Pack on disk is untouched.
	raw, _ := p.Read("index.html")
	if !strings.Contains(string(raw), "Docs/Guide.html") {
		t.Fatal("pack file on disk must not be modified")
	}
}

func TestIncrementalUpdateAndCancel(t *testing.T) {
	p := fixturePack(t)
	store := mapping.NewStore()
	mustSet(t, store, mapping.Entry{ID: "m1", Old: "docs/guide.html", New: "v1/guide.html", Source: "test"})
	eng := New(p, store, nil, nil)
	if _, err := eng.Run("test"); err != nil {
		t.Fatal(err)
	}

	report, err := eng.UpdateMapping(mapping.Entry{ID: "m1", Old: "docs/guide.html", New: "v2/guide.html", Source: "user-edit"})
	if err != nil {
		t.Fatal(err)
	}
	if !report.Incremental {
		t.Fatal("expected incremental report")
	}
	// Only the affected link is recomputed.
	if len(report.Rewrites) != 1 || report.Rewrites[0].New != "v2/guide.html" {
		t.Fatalf("incremental rewrites = %+v", report.Rewrites)
	}
	if !strings.Contains(string(eng.Overlay("index.html")), "v2/guide.html") {
		t.Fatal("overlay not updated")
	}

	// Cancel restores the original target.
	if _, err := eng.CancelUpdate("m1"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(eng.Overlay("index.html")), "v1/guide.html") {
		t.Fatal("cancel did not restore original target")
	}
}

func TestRestoreKeepsProvenance(t *testing.T) {
	p := fixturePack(t)
	store := mapping.NewStore()
	mustSet(t, store, mapping.Entry{ID: "m1", Old: "docs/guide.html", New: "new/guide.html", Source: "test"})
	eng := New(p, store, nil, nil)
	eng.Snapshot("pre-run")
	report, err := eng.Run("test")
	if err != nil {
		t.Fatal(err)
	}
	if err := eng.Restore(report); err != nil {
		t.Fatal(err)
	}
	if eng.Overlay("index.html") != nil {
		t.Fatal("restore should roll back overlay")
	}
	// Provenance of the undone work is still visible in the report.
	if len(report.Rewrites) == 0 || report.Rewrites[0].MappingSource == "" {
		t.Fatal("diff provenance lost after restore")
	}
	// Journal shows both the run and the restore.
	runs := eng.Journal().Runs
	if len(runs) != 2 || runs[1].Op != "restore" {
		t.Fatalf("journal = %+v", runs)
	}
}

func TestJournalRecordsErrorStep(t *testing.T) {
	p := fixturePack(t)
	eng := New(p, mapping.NewStore(), nil, nil)
	missing := filepath.Join(t.TempDir(), "nope.json")
	if _, err := eng.ImportMappings(missing); err == nil {
		t.Fatal("expected import error")
	}
	runs := eng.Journal().Runs
	if len(runs) != 1 || runs[0].ErrorStep != "read-file" {
		t.Fatalf("journal = %+v", runs)
	}
	if !strings.HasPrefix(runs[0].Source, "import:") {
		t.Fatalf("provenance missing: %+v", runs[0])
	}
}

func mustSet(t *testing.T, s *mapping.Store, e mapping.Entry) {
	t.Helper()
	if err := s.Set(e); err != nil {
		t.Fatal(err)
	}
}
