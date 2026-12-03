package loan

import (
	"errors"
	"testing"
	"time"
)

func fixedClock() Clock {
	base := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	return func() time.Time { return base }
}

func testService() *Service {
	return NewService().WithClock(fixedClock())
}

func painting(id string, modes ...TransportMode) Exhibit {
	return Exhibit{ID: id, Title: "Painting " + id, Category: CategoryPainting, Transports: modes}
}

func ceramic(id string, modes ...TransportMode) Exhibit {
	return Exhibit{ID: id, Title: "Ceramic " + id, Category: CategoryCeramic, Transports: modes}
}

func findMaterial(t *testing.T, app *Application, code string) *Material {
	t.Helper()
	for i := range app.Materials {
		if app.Materials[i].Code == code {
			return &app.Materials[i]
		}
	}
	return nil
}

func findSign(t *testing.T, app *Application, code string) *Countersign {
	t.Helper()
	for i := range app.Countersigns {
		if app.Countersigns[i].Code == code {
			return &app.Countersigns[i]
		}
	}
	return nil
}

// Requirements follow category and transport, and shared requirements
// carry multiple exhibit sources.
func TestCreateApplication_RecomputesRequirements(t *testing.T) {
	svc := testService()
	app, err := svc.CreateApplication("app-1", []Exhibit{
		painting("e1", TransportLand),
		ceramic("e2", TransportLand),
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if app.Version != 0 || app.Status != StatusDraft {
		t.Fatalf("unexpected initial state: version=%d status=%s", app.Version, app.Status)
	}

	land := findMaterial(t, app, "mat_land_route")
	if land == nil {
		t.Fatal("shared land route material missing")
	}
	if got := exhibitIDs(land.RequiredBy); len(got) != 2 || got[0] != "e1" || got[1] != "e2" {
		t.Fatalf("shared material should reference both exhibits, got %v", got)
	}

	if findMaterial(t, app, "mat_painting_condition") == nil {
		t.Error("painting category material missing")
	}
	if findMaterial(t, app, "mat_ceramic_fragility") == nil {
		t.Error("ceramic category material missing")
	}

	// sign_conservator is required by both painting and ceramic categories.
	conservator := findSign(t, app, "sign_conservator")
	if conservator == nil {
		t.Fatal("shared conservator countersign missing")
	}
	if got := exhibitIDs(conservator.RequiredBy); len(got) != 2 {
		t.Fatalf("conservator sign should cover 2 exhibits, got %v", got)
	}
	registrar := findSign(t, app, "sign_registrar")
	if registrar == nil || len(exhibitIDs(registrar.RequiredBy)) != 2 {
		t.Fatal("transport countersign should cover both land exhibits")
	}
}

// Removing an exhibit deletes only its exclusive materials; shared
// materials survive with recomputed sources, and countersigns recompute.
func TestRemoveExhibit_ExclusiveDeletedSharedKept(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{
		painting("e1", TransportLand),
		ceramic("e2", TransportLand),
	})

	updated, err := svc.RemoveExhibit("app-1", app.Version, "e1")
	if err != nil {
		t.Fatalf("remove: %v", err)
	}
	if updated.Version != 1 {
		t.Fatalf("version should advance to 1, got %d", updated.Version)
	}

	// Exclusive painting material is gone.
	if findMaterial(t, updated, "mat_painting_condition") != nil {
		t.Error("exclusive painting material must be deleted")
	}
	// Exclusive painting source removed from shared land route.
	land := findMaterial(t, updated, "mat_land_route")
	if land == nil {
		t.Fatal("shared land route material must be retained")
	}
	if got := exhibitIDs(land.RequiredBy); len(got) != 1 || got[0] != "e2" {
		t.Fatalf("shared material should now reference only e2, got %v", got)
	}
	// Countersigns recompute: conservator still needed by ceramic.
	conservator := findSign(t, updated, "sign_conservator")
	if conservator == nil || len(exhibitIDs(conservator.RequiredBy)) != 1 {
		t.Fatalf("conservator sign should recompute to e2 only, got %+v", conservator)
	}
	// Registrar transport sign remains for the surviving land exhibit.
	if findSign(t, updated, "sign_registrar") == nil {
		t.Error("registrar sign must remain while a land exhibit survives")
	}

	// Removing the last exhibit drops all requirements.
	final, err := svc.RemoveExhibit("app-1", updated.Version, "e2")
	if err != nil {
		t.Fatalf("remove last: %v", err)
	}
	if len(final.Materials) != 0 || len(final.Countersigns) != 0 {
		t.Fatalf("no exhibits must leave no requirements, got mats=%d signs=%d",
			len(final.Materials), len(final.Countersigns))
	}
}

// Adding an exhibit introduces only the newly relevant requirements.
func TestAddExhibit_OnlyAddsRelevantRequirements(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})

	updated, err := svc.AddExhibit("app-1", app.Version, ceramic("e2", TransportAir))
	if err != nil {
		t.Fatalf("add: %v", err)
	}
	if findMaterial(t, updated, "mat_air_iat") == nil {
		t.Error("air transport material must be added with new exhibit")
	}
	land := findMaterial(t, updated, "mat_land_route")
	if land == nil || len(exhibitIDs(land.RequiredBy)) != 1 {
		t.Fatal("existing land requirement must stay scoped to e1")
	}
	if _, err := svc.AddExhibit("app-1", updated.Version, ceramic("e2", TransportAir)); !errors.Is(err, ErrDuplicateExhibit) {
		t.Fatalf("expected duplicate error, got %v", err)
	}
}

// A commit against a stale base version is rejected, so fast target
// switching can never restore an older version over a newer edit.
func TestStaleBaseVersion_Rejected(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})

	first, err := svc.AddExhibit("app-1", app.Version, ceramic("e2", TransportAir))
	if err != nil {
		t.Fatalf("first add: %v", err)
	}
	// Retry the same request against the now-stale version 0.
	if _, err := svc.AddExhibit("app-1", app.Version, ceramic("e3", TransportSea)); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected conflict on stale version, got %v", err)
	}
	// The newer edit is intact; no partial state leaked in.
	current, _ := svc.GetApplication("app-1")
	if current.Version != first.Version || len(current.Exhibits) != 2 {
		t.Fatalf("newer state corrupted: version=%d exhibits=%d", current.Version, len(current.Exhibits))
	}

	// Payload reads are also version-addressed.
	if _, err := svc.GetPayload("app-1", app.Version); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected payload version conflict, got %v", err)
	}
	payload, err := svc.GetPayload("app-1", current.Version)
	if err != nil {
		t.Fatalf("payload: %v", err)
	}
	if payload.Version != current.Version {
		t.Fatal("payload must echo the requested version")
	}
}

// Unknown category/transport and empty fields are rejected rather than
// silently defaulted.
func TestValidation_NoFabricatedDefaults(t *testing.T) {
	svc := testService()
	if _, err := svc.CreateApplication("app-1", nil); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for empty exhibits, got %v", err)
	}
	bad := Exhibit{ID: "x", Title: "x", Category: "dinosaur", Transports: []TransportMode{TransportLand}}
	if _, err := svc.CreateApplication("app-1", []Exhibit{bad}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for bad category, got %v", err)
	}
	badTransport := painting("e1", "teleport")
	if _, err := svc.CreateApplication("app-1", []Exhibit{badTransport}); !errors.Is(err, ErrValidation) {
		t.Fatalf("expected validation error for bad transport, got %v", err)
	}
}
