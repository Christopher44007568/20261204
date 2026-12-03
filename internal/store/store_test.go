package store

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"pubcheck/internal/domain"
	"pubcheck/internal/exporter"
)

type fakeClock struct{ current time.Time }

func (clock *fakeClock) now() time.Time {
	clock.current = clock.current.Add(time.Second)
	return clock.current
}

func newTestStore(t *testing.T) (*Store, *fakeClock, string) {
	t.Helper()
	dir := t.TempDir()
	clock := &fakeClock{current: time.Date(2026, 12, 4, 2, 0, 0, 0, time.UTC)}
	st := New(clock.now, exporter.FileExporter{}, dir)
	return st, clock, dir
}

func sampleDocument() *domain.Document {
	return &domain.Document{
		ID:    "doc-1",
		Title: "release notes",
		Blocks: []domain.Block{
			{ID: "b1", Kind: "body", Label: "intro", Content: "Hello world. Contact me at alice@example.com later."},
			{ID: "b2", Kind: "body", Label: "legal", Content: "Licensed under MIT License. See https://example.com/license for details."},
		},
		ReleaseNote: domain.ReleaseNote{
			Version: "1.0.0",
			Date:    "2026-12-04",
			Summary: "initial public release with full notes",
		},
	}
}

func checkByType(checks []domain.Check, checkType string) domain.Check {
	for _, check := range checks {
		if check.Type == checkType {
			return check
		}
	}
	return domain.Check{}
}

func findCheck(doc *domain.Document, checkType, blockID string) *domain.Check {
	for index := range doc.Checks {
		if doc.Checks[index].Type == checkType && doc.Checks[index].Location.BlockID == blockID {
			return &doc.Checks[index]
		}
	}
	return nil
}

func passAllChecks(t *testing.T, st *Store, docID string) {
	t.Helper()
	for _, checkType := range []string{
		domain.CheckCopyright, domain.CheckLink,
		domain.CheckSensitive, domain.CheckReleaseNote,
	} {
		checks, err := st.RunChecks(docID, checkType)
		if err != nil {
			t.Fatalf("run %s: %v", checkType, err)
		}
		for _, check := range checks {
			if check.Status == domain.StatusFailed &&
				(check.Type == domain.CheckCopyright || check.Type == domain.CheckSensitive) {
				if _, err := st.ConfirmFinding(docID, check.ID); err != nil {
					t.Fatalf("confirm %s: %v", check.ID, err)
				}
			}
		}
	}
}

func TestCreateDocumentFingerprintsBlocksAndNote(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	if doc.Blocks[0].Fingerprint == "" || doc.ReleaseNote.Digest == "" {
		t.Fatal("fingerprints must be populated")
	}
	if doc.Fingerprint != domain.DocumentFingerprint(doc.Blocks, doc.ReleaseNote) {
		t.Fatal("document fingerprint must match final content")
	}
}

func TestBlockChangeInvalidatesOnlyPointingChecks(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	passAllChecks(t, st, doc.ID)

	doc, err := st.UpdateBlock(doc.ID, "b1", "totally rewritten intro without markers")
	if err != nil {
		t.Fatal(err)
	}
	b1Sensitive := findCheck(doc, domain.CheckSensitive, "b1")
	if b1Sensitive == nil || b1Sensitive.Status != domain.StatusInvalidated {
		t.Fatal("check pointing at changed block must be invalidated")
	}
	if b1Sensitive.RetainedEvidence == nil || len(b1Sensitive.RetainedEvidence.Findings) == 0 {
		t.Fatal("sensitive check must retain confirmed evidence after invalidation")
	}
	b2Link := findCheck(doc, domain.CheckLink, "b2")
	if b2Link == nil || b2Link.Status != domain.StatusPassed {
		t.Fatal("check anchored at another location must remain passed")
	}
}

func TestSensitiveCheckDetectsAndKeepsEvidence(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	checks, err := st.RunChecks(doc.ID, domain.CheckSensitive)
	if err != nil {
		t.Fatal(err)
	}
	check := checkByType(checks, domain.CheckSensitive)
	if check.Status != domain.StatusFailed || len(check.Findings) != 1 {
		t.Fatalf("expected one failed sensitive finding, got %+v", check)
	}
	confirmed, err := st.ConfirmFinding(doc.ID, check.ID)
	if err != nil {
		t.Fatal(err)
	}
	if confirmed.Status != domain.StatusPassed || confirmed.RetainedEvidence == nil {
		t.Fatal("confirmed sensitive check must keep its basis")
	}
}

func TestReleaseNoteEditRecomputesDigestAndFingerprint(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	oldDigest := doc.ReleaseNote.Digest
	oldFingerprint := doc.Fingerprint
	if _, err := st.RunChecks(doc.ID, domain.CheckReleaseNote); err != nil {
		t.Fatal(err)
	}
	updated, err := st.UpdateReleaseNote(doc.ID, "1.1.0", "2026-12-05", "second release with corrected wording")
	if err != nil {
		t.Fatal(err)
	}
	if updated.ReleaseNote.Digest == oldDigest {
		t.Fatal("release note digest must be recomputed after edit")
	}
	if updated.Fingerprint == oldFingerprint {
		t.Fatal("document fingerprint must change with the version note")
	}
	noteCheck := findCheck(updated, domain.CheckReleaseNote, "release-note")
	if noteCheck == nil || noteCheck.Status != domain.StatusInvalidated {
		t.Fatal("release note check must be invalidated by note edit")
	}
}

func TestConfirmDeniedForLinkChecks(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	checks, _ := st.RunChecks(doc.ID, domain.CheckLink)
	if _, err := st.ConfirmFinding(doc.ID, checks[0].ID); err == nil {
		t.Fatal("link checks cannot be manually confirmed")
	}
}

func TestStagedPackageFingerprintMatchesFinalContent(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	passAllChecks(t, st, doc.ID)
	doc, _ = st.GetDocument(doc.ID)
	pkg, err := st.BuildPackage(doc.ID)
	if err != nil {
		t.Fatal(err)
	}
	if pkg.VersionFingerprint != doc.Fingerprint {
		t.Fatal("package version fingerprint must equal final content fingerprint")
	}
	if pkg.CheckedAt.IsZero() {
		t.Fatal("package must record check time")
	}
}

func TestContentChangeMarksPublishedPackageStale(t *testing.T) {
	st, _, dir := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	passAllChecks(t, st, doc.ID)
	pkg, _ := st.BuildPackage(doc.ID)
	exported, err := st.ExportPackage(doc.ID, pkg.ID, false)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, exported.ID+".json")); err != nil {
		t.Fatalf("export file missing: %v", err)
	}
	updated, _ := st.UpdateBlock(doc.ID, "b1", "changed after export with alice@example.com still present")
	stored := findPackage(updated, exported.ID)
	if stored == nil || stored.Status != domain.PackageStale {
		t.Fatal("published package with mismatched fingerprint must become stale")
	}
}

func TestFailedExportDoesNotLeavePublishableOldPackage(t *testing.T) {
	st, _, dir := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	passAllChecks(t, st, doc.ID)
	first, _ := st.BuildPackage(doc.ID)
	if _, err := st.ExportPackage(doc.ID, first.ID, false); err != nil {
		t.Fatal(err)
	}
	// Change content, re-validate, then build a replacement whose export fails.
	if _, err := st.UpdateBlock(doc.ID, "b1", "revised intro without sensitive data and Licensed under MIT License"); err != nil {
		t.Fatal(err)
	}
	passAllChecks(t, st, doc.ID)
	second, err := st.BuildPackage(doc.ID)
	if err != nil {
		t.Fatalf("second build: %v", err)
	}
	if second.ID == first.ID {
		t.Fatal("changed content must produce a distinct package id")
	}
	if _, err := st.ExportPackage(doc.ID, second.ID, true); err == nil {
		t.Fatal("forced export failure must return an error")
	}
	updated, _ := st.GetDocument(doc.ID)
	for _, pkg := range updated.Packages {
		if pkg.Status == domain.PackagePublished {
			t.Fatalf("no package may remain publishable after failed export: %+v", pkg)
		}
	}
	failed := findPackage(updated, second.ID)
	if failed == nil || failed.Status != domain.PackageFailed || failed.FailureReason == "" {
		t.Fatal("failed package must record its failure reason")
	}
	firstPkg := findPackage(updated, first.ID)
	if firstPkg == nil || firstPkg.Status == domain.PackagePublished {
		t.Fatal("old package must no longer be publishable after the replacement build")
	}
	if _, err := os.Stat(filepath.Join(dir, first.ID+".json")); err == nil {
		t.Fatal("old export file should not count as a publishable package record")
	}
}

func TestBuildBlockedWhenChecksInvalidated(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	passAllChecks(t, st, doc.ID)
	if _, err := st.UpdateBlock(doc.ID, "b2", "changed legal text without license"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.BuildPackage(doc.ID); err == nil {
		t.Fatal("build must be blocked while checks are invalidated")
	}
}

func TestBatchProducesDeterministicRecordIDs(t *testing.T) {
	st, _, _ := newTestStore(t)
	doc := st.CreateDocument(sampleDocument())
	items := []BatchItem{
		{Op: "runCheck", DocID: doc.ID, CheckType: domain.CheckCopyright},
		{Op: "updateReleaseNote", DocID: doc.ID, Version: "2.0.0", Date: "2026-12-06", Summary: "batch updated release note text"},
	}
	first := st.RunBatch(items)
	second := st.RunBatch(items)
	if len(first) != len(second) {
		t.Fatal("batch length must be stable")
	}
	for index := range first {
		if first[index].RecordID != second[index].RecordID {
			t.Fatal("batch record IDs must be deterministic for repeatable tests")
		}
	}
	if first[1].Status != "succeeded" {
		t.Fatalf("batch item should succeed: %+v", first[1])
	}
}

func findPackage(doc *domain.Document, packageID string) *domain.Package {
	for index := range doc.Packages {
		if doc.Packages[index].ID == packageID {
			return &doc.Packages[index]
		}
	}
	return nil
}
