package checker

import (
	"testing"
	"time"

	"pubcheck/internal/domain"
)

func TestRuleOutputsLocationsAndDeterministicIDs(t *testing.T) {
	clock := func() time.Time {
		return time.Date(2026, 12, 4, 4, 0, 0, 0, time.UTC)
	}
	engine := New(clock)
	doc := &domain.Document{
		ID: "doc-engine",
		Blocks: []domain.Block{
			{ID: "b1", Kind: "body", Label: "intro", Content: "see https://example.com/a and mail me"},
		},
		ReleaseNote: domain.ReleaseNote{
			Version: "bad", Date: "2026-12-04",
			Summary: "short", Digest: "digest-x",
		},
	}
	links := engine.Run(doc, domain.CheckLink)
	if len(links) != 1 || links[0].Status != domain.StatusPassed {
		t.Fatalf("expected one passed link check, got %+v", links)
	}
	if links[0].Location.BlockID != "b1" || links[0].Findings[0].Location.Offset != 4 {
		t.Fatalf("link finding must carry exact location: %+v", links[0])
	}
	notes := engine.Run(doc, domain.CheckReleaseNote)
	if len(notes) != 1 || notes[0].Status != domain.StatusFailed {
		t.Fatalf("invalid release note must fail: %+v", notes)
	}
	again := engine.Run(doc, domain.CheckLink)
	if again[0].ID != links[0].ID {
		t.Fatal("check IDs must be deterministic across runs")
	}
	if again[0].RuleVersion != RuleVersion {
		t.Fatal("rule version must be reported for repeatable test assertions")
	}
}
