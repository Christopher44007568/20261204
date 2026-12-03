package loan

import (
	"errors"
	"testing"
)

// Staging a new transport mode only supplements the related requirements
// once committed; the stored application is untouched until commit.
func TestStageTransport_OnlySupplementsRelevantRequirements(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})

	draft, err := svc.StageTransportAddition("app-1", app.Version, "e1", TransportAir)
	if err != nil {
		t.Fatalf("stage: %v", err)
	}
	if len(draft.Changes) != 1 || draft.Changes[0].AddedMode != TransportAir {
		t.Fatalf("unexpected draft changes: %+v", draft.Changes)
	}

	// The committed application must remain on the original version.
	unchanged, _ := svc.GetApplication("app-1")
	if unchanged.Version != app.Version {
		t.Fatal("staging must not mutate the application")
	}
	if findMaterial(t, unchanged, "mat_air_iat") != nil {
		t.Fatal("air requirement must not exist before draft commit")
	}

	committed, err := svc.CommitDraft("app-1", "key-1")
	if err != nil {
		t.Fatalf("commit: %v", err)
	}
	if committed.Version != 1 {
		t.Fatalf("commit should advance version once, got %d", committed.Version)
	}
	air := findMaterial(t, committed, "mat_air_iat")
	if air == nil || len(exhibitIDs(air.RequiredBy)) != 1 {
		t.Fatal("air material should be added by the new transport mode")
	}
	// The original land requirement is retained.
	if findMaterial(t, committed, "mat_land_route") == nil {
		t.Fatal("original land requirement must be retained")
	}
	// Air freight countersign is added to the existing approvals.
	if findSign(t, committed, "sign_air_freight") == nil {
		t.Fatal("air freight countersign must be added")
	}

	// The committed draft is retained only as an idempotency anchor.
	anchor, err := svc.GetDraft("app-1")
	if err != nil || !anchor.Committed {
		t.Fatalf("committed draft should remain as anchor, got %+v err=%v", anchor, err)
	}
	if err := svc.CancelDraft("app-1"); err != nil {
		t.Fatalf("clearing anchor: %v", err)
	}
	if _, err := svc.GetDraft("app-1"); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("anchor should be clearable, got %v", err)
	}
}

// Cancelling a staged draft restores the original application exactly.
func TestCancelDraft_RestoresOriginalApplication(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})

	if _, err := svc.StageTransportAddition("app-1", app.Version, "e1", TransportAir); err != nil {
		t.Fatalf("stage: %v", err)
	}
	if err := svc.CancelDraft("app-1"); err != nil {
		t.Fatalf("cancel: %v", err)
	}
	current, _ := svc.GetApplication("app-1")
	if current.Version != app.Version {
		t.Fatal("cancel must not advance the version")
	}
	if findMaterial(t, current, "mat_air_iat") != nil {
		t.Fatal("cancelled draft must not add any requirement")
	}
	if len(current.Exhibits[0].Transports) != 1 || current.Exhibits[0].Transports[0] != TransportLand {
		t.Fatalf("original transport must be restored, got %v", current.Exhibits[0].Transports)
	}
	if err := svc.CancelDraft("app-1"); !errors.Is(err, ErrNoDraft) {
		t.Fatalf("double cancel should report no draft, got %v", err)
	}
}

// A draft built on an old version cannot commit over newer edits.
func TestCommitDraft_StaleVersionConflict(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})

	if _, err := svc.StageTransportAddition("app-1", app.Version, "e1", TransportAir); err != nil {
		t.Fatalf("stage: %v", err)
	}
	// A concurrent edit advances the application version.
	if _, err := svc.AddExhibit("app-1", app.Version, ceramic("e2", TransportSea)); err != nil {
		t.Fatalf("concurrent add: %v", err)
	}
	if _, err := svc.CommitDraft("app-1", "key-stale"); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale draft commit must conflict, got %v", err)
	}
	current, _ := svc.GetApplication("app-1")
	if findMaterial(t, current, "mat_air_iat") != nil {
		t.Fatal("rejected draft must not have changed application requirements")
	}
}

// Re-adding an already present transport mode is rejected.
func TestStageTransport_DuplicateModeRejected(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})
	if _, err := svc.StageTransportAddition("app-1", app.Version, "e1", TransportLand); !errors.Is(err, ErrValidation) {
		t.Fatalf("duplicate mode should be rejected, got %v", err)
	}
}
