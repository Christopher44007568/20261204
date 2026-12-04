package perm

import (
	"encoding/json"
	"sync"
	"testing"
)

func cellMap(t *testing.T, st *Store) map[string]Cell {
	t.Helper()
	m := map[string]Cell{}
	for _, c := range st.Matrix().Cells {
		m[c.PluginID+":"+string(c.Capability)] = c
	}
	return m
}

func TestSeedMatrixCoversAllSources(t *testing.T) {
	st := NewStore()
	cells := cellMap(t, st)
	seen := map[Source]bool{}
	for _, c := range cells {
		seen[c.Source] = true
	}
	for _, src := range []Source{SourceDefault, SourceInherited, SourceExplicit, SourceUndeclared} {
		if !seen[src] {
			t.Fatalf("seed matrix missing source layer %q", src)
		}
	}
	if len(cells) != len(AllCapabilities)*len(st.ListPlugins()) {
		t.Fatalf("expected %d cells, got %d", len(AllCapabilities)*len(st.ListPlugins()), len(cells))
	}
	host := st.Host()
	if len(host.Capabilities) != 4 {
		t.Fatalf("host should possess all four capabilities, got %v", host.Capabilities)
	}
}

func TestUndeclaredCapabilityNeverAutoAllowed(t *testing.T) {
	st := NewStore()
	cases := []struct{ plugin, cap string }{
		{"notes", "clipboard"}, // profile grants clipboard, manifest omits it
		{"notes", "download"},  // host has download, manifest omits it
		{"clipboard-helper", "storage"},
		{"clipboard-helper", "download"},
		{"exporter", "message"}, // trusted profile grants message, manifest omits it
		{"chat-widget", "storage"},
		{"image-picker", "message"},
	}
	for _, tc := range cases {
		c, err := st.Evaluate(tc.plugin, Capability(tc.cap))
		if err != nil {
			t.Fatalf("evaluate %s/%s: %v", tc.plugin, tc.cap, err)
		}
		if c.Declared || c.Source != SourceUndeclared || c.Effective != DecisionDeny {
			t.Fatalf("%s/%s expected undeclared deny, got source=%s effective=%s declared=%v",
				tc.plugin, tc.cap, c.Source, c.Effective, c.Declared)
		}
	}

	// Even an explicit override attempt on an undeclared cap is rejected.
	if _, err := st.SetOverride("notes", CapClipboard, DecisionAllow, OriginUser, "", ""); err == nil {
		t.Fatal("override on undeclared capability must be rejected")
	}
}

func TestExplicitPrecedenceAndClearFallsBack(t *testing.T) {
	st := NewStore()
	key := "exporter:storage"
	before := cellMap(t, st)[key]
	if before.Source != SourceInherited || before.Effective != DecisionAllow {
		t.Fatalf("seed exporter/storage should be inherited allow, got %s/%s", before.Source, before.Effective)
	}

	c, err := st.SetOverride("exporter", CapStorage, DecisionDeny, OriginUser, "", "测试撤回")
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceExplicit || c.Effective != DecisionDeny || c.Override == nil {
		t.Fatalf("after override expected explicit deny, got %s/%s", c.Source, c.Effective)
	}

	c, err = st.ClearOverride("exporter", CapStorage)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceInherited || c.Effective != DecisionAllow {
		t.Fatalf("after clear expected inherited allow, got %s/%s", c.Source, c.Effective)
	}
}

func TestRevokeTakesEffectImmediately(t *testing.T) {
	st := NewStore()
	c, err := st.Revoke("notes", CapStorage)
	if err != nil {
		t.Fatal(err)
	}
	if c.Source != SourceExplicit || c.Effective != DecisionDeny {
		t.Fatalf("revoke should produce explicit deny, got %s/%s", c.Source, c.Effective)
	}
	// A fresh evaluation (as the runtime gateway would do) observes it.
	c2, err := st.Evaluate("notes", CapStorage)
	if err != nil || c2.Effective != DecisionDeny || c2.Source != SourceExplicit {
		t.Fatalf("revocation not visible on re-evaluation: %+v err=%v", c2, err)
	}
	// The inherited review item for this cell is auto-resolved.
	item, err := st.GetReview("review:notes:storage:inherited")
	if err != nil {
		t.Fatal(err)
	}
	if item.Status != ReviewResolved || item.Resolution != "explicit_deny" {
		t.Fatalf("expected inherited review resolved by revoke, got %s/%s", item.Status, item.Resolution)
	}
}

func TestRebuildDoesNotInheritOldGrants(t *testing.T) {
	st := NewStore()
	old, _ := st.GetPlugin("notes")
	if _, err := st.SetOverride("notes", CapStorage, DecisionAllow, OriginUser, "", "旧构建显式授权"); err != nil {
		t.Fatal(err)
	}
	before, _ := st.Evaluate("notes", CapStorage)
	if before.Source != SourceExplicit || before.BuildID != old.BuildID {
		t.Fatalf("setup failed: %+v", before)
	}

	p, archived, err := st.Rebuild("notes")
	if err != nil {
		t.Fatal(err)
	}
	if p.BuildID == old.BuildID || p.Generation != old.Generation+1 {
		t.Fatalf("rebuild must issue new build identity: old=%s new=%s gen %d->%d",
			old.BuildID, p.BuildID, old.Generation, p.Generation)
	}
	if archived != 1 {
		t.Fatalf("expected 1 archived override, got %d", archived)
	}

	after, err := st.Evaluate("notes", CapStorage)
	if err != nil {
		t.Fatal(err)
	}
	if after.BuildID != p.BuildID || after.Source != SourceInherited {
		t.Fatalf("new build must not inherit explicit grant: source=%s build=%s", after.Source, after.BuildID)
	}
	if after.Effective != DecisionAllow {
		t.Fatalf("inherited policy still allows storage; got %s", after.Effective)
	}

	builds, err := st.Builds("notes")
	if err != nil || len(builds) != 2 || !builds[0].Current {
		t.Fatalf("build history wrong: %+v err=%v", builds, err)
	}
	// Old explicit rule is archived, not deleted.
	exported := st.Export()
	foundArchived := false
	for _, ep := range exported.Plugins {
		if ep.ID == "notes" {
			for _, ov := range ep.Overrides {
				if ov.BuildID == old.BuildID {
					foundArchived = true
				}
			}
		}
	}
	if foundArchived {
		t.Fatal("export of current config must not include old-build overrides as active")
	}
}

func TestExportImportRoundTripPreservesSources(t *testing.T) {
	st1 := NewStore()
	mustSet := func(pid, cap string, d Decision) {
		t.Helper()
		if _, err := st1.SetOverride(pid, Capability(cap), d, OriginUser, "", "round-trip"); err != nil {
			t.Fatal(err)
		}
	}
	mustSet("notes", "message", DecisionDeny)
	mustSet("exporter", "storage", DecisionDeny)
	mustSet("chat-widget", "message", DecisionAllow)

	bundleJSON, err := st1.ExportJSON()
	if err != nil {
		t.Fatal(err)
	}
	var bundle ExportBundle
	if err := json.Unmarshal(bundleJSON, &bundle); err != nil {
		t.Fatal(err)
	}
	if bundle.Format != ExportFormat || bundle.SchemaVersion != 1 {
		t.Fatalf("bad bundle header: %s v%d", bundle.Format, bundle.SchemaVersion)
	}

	st2 := NewStore()
	report, err := st2.Import(bundleJSON)
	if err != nil {
		t.Fatal(err)
	}
	if report.OverridesSaved != 5 { // 2 seed explicit + 3 new
		t.Fatalf("expected 5 restored overrides, got %d (warnings=%v)", report.OverridesSaved, report.Warnings)
	}
	// chat-widget declares only message, so its download is undeclared;
	// image-picker/download is the sole pure-default cell after mutations.
	wantSources := map[string]int{"undeclared": 11, "explicit": 5, "inherited": 3, "default": 1}
	for src, n := range wantSources {
		if report.PreservedSources[src] != n {
			t.Fatalf("source preservation mismatch for %s: got %d want %d (map=%v)",
				src, report.PreservedSources[src], n, report.PreservedSources)
		}
	}

	m1 := cellMap(t, st1)
	m2 := cellMap(t, st2)
	if len(m1) != len(m2) {
		t.Fatalf("cell count differs %d vs %d", len(m1), len(m2))
	}
	for key, c1 := range m1 {
		c2, ok := m2[key]
		if !ok {
			t.Fatalf("missing cell %s after import", key)
		}
		if c1.Effective != c2.Effective || c1.Source != c2.Source {
			t.Fatalf("source/decision not preserved for %s: (%s/%s) -> (%s/%s)",
				key, c1.Source, c1.Effective, c2.Source, c2.Effective)
		}
	}

	// Imported explicit rules carry import provenance and open review items.
	imp, err := st2.GetReview("review:notes:message:import:" + report.BatchID)
	if err != nil || imp.Status != ReviewOpen || imp.Source != SourceExplicit {
		t.Fatalf("imported review item missing/wrong: %+v err=%v", imp, err)
	}
	c, _ := st2.Evaluate("notes", CapMessage)
	if c.Override == nil || c.Override.Origin != OriginImport || c.Override.BatchID != report.BatchID {
		t.Fatalf("imported override provenance wrong: %+v", c.Override)
	}

	// Second round trip (export from imported store -> fresh store) stays stable.
	b2, _ := st2.ExportJSON()
	st3 := NewStore()
	if _, err := st3.Import(b2); err != nil {
		t.Fatal(err)
	}
	m3 := cellMap(t, st3)
	for key, c1 := range m1 {
		c3 := m3[key]
		if c1.Source != c3.Source || c1.Effective != c3.Effective {
			t.Fatalf("second round trip drifted at %s: %s/%s -> %s/%s", key, c1.Source, c1.Effective, c3.Source, c3.Effective)
		}
	}
}

func TestImportRejectsUndeclaredOverride(t *testing.T) {
	bundle := ExportBundle{
		Format: ExportFormat, SchemaVersion: 1,
		Host:     HostProfile{Name: "h", Capabilities: AllCapabilities},
		Defaults: map[Capability]Decision{CapClipboard: DecisionDeny, CapDownload: DecisionDeny, CapStorage: DecisionDeny, CapMessage: DecisionAllow},
		Profiles: map[string]PolicyProfile{},
		Plugins: []ExportPlugin{{
			Plugin: Plugin{ID: "notes", Name: "Notes", BuildID: "b-notes-v1.2.0", Generation: 1,
				Declared: []Capability{CapStorage, CapMessage}},
			Overrides: []Override{{PluginID: "notes", BuildID: "b-notes-v1.2.0", Capability: CapClipboard, Decision: DecisionAllow}},
		}},
	}
	raw, _ := json.Marshal(bundle)
	st := NewStore()
	report, err := st.Import(raw)
	if err != nil {
		t.Fatal(err)
	}
	if report.OverridesSaved != 0 || len(report.Warnings) == 0 {
		t.Fatalf("undeclared override must be rejected with warning, report=%+v", report)
	}
	c, _ := st.Evaluate("notes", CapClipboard)
	if c.Source != SourceUndeclared || c.Effective != DecisionDeny {
		t.Fatalf("undeclared cell changed by import: %s/%s", c.Source, c.Effective)
	}
}

func TestReviewLocatorAndParallelResolve(t *testing.T) {
	st := NewStore()
	items := st.ListReviews("open")
	if len(items) != 5 {
		t.Fatalf("expected 5 seeded inherited review items, got %d", len(items))
	}
	for _, r := range items {
		route, got, err := st.LocateReview(r.ID)
		if err != nil {
			t.Fatal(err)
		}
		if route.PluginID != r.PluginID || route.Capability != r.Capability {
			t.Fatalf("locator route mismatch for %s", r.ID)
		}
		if got.Locator != "#/matrix/"+r.PluginID+"/"+string(r.Capability) {
			t.Fatalf("bad locator %q", got.Locator)
		}
		_, cell, err := st.LocateCell(r.PluginID, r.Capability)
		if err != nil || cell.Locator != r.Locator {
			t.Fatalf("LocateCell mismatch: %+v err=%v", cell, err)
		}
	}

	// Parallel entries process the same item; exactly one wins.
	const n = 16
	var wg sync.WaitGroup
	changed := make(chan bool, n)
	decisions := []Decision{DecisionAllow, DecisionDeny}
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d := decisions[i%2]
			_, _, changedFlag, err := st.ResolveReview("review:notes:storage:inherited", &d)
			if err != nil {
				t.Errorf("parallel resolve error: %v", err)
				return
			}
			changed <- changedFlag
		}(i)
	}
	wg.Wait()
	close(changed)
	wins := 0
	for ch := range changed {
		if ch {
			wins++
		}
	}
	if wins != 1 {
		t.Fatalf("expected exactly one parallel resolver to win, got %d", wins)
	}
	item, _ := st.GetReview("review:notes:storage:inherited")
	if item.Status != ReviewResolved {
		t.Fatalf("item should be resolved, got %s", item.Status)
	}
	c, _ := st.Evaluate("notes", CapStorage)
	if c.Source != SourceExplicit || (c.Effective != DecisionAllow && c.Effective != DecisionDeny) {
		t.Fatalf("winning decision not applied: %s/%s", c.Source, c.Effective)
	}
}

func TestConcurrentMutationsAreSafe(t *testing.T) {
	st := NewStore()
	var wg sync.WaitGroup
	caps := []Capability{CapClipboard, CapDownload, CapStorage, CapMessage}
	for i := 0; i < 32; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			pid := []string{"chat-widget", "image-picker"}[i%2]
			cap := caps[i%4]
			// chat-widget only declares message; image-picker declares clipboard/download.
			// Use only declared cells to avoid domain rejection.
			switch pid {
			case "chat-widget":
				cap = CapMessage
			case "image-picker":
				if i%2 == 0 {
					cap = CapClipboard
				} else {
					cap = CapDownload
				}
			}
			d := DecisionAllow
			if i%3 == 0 {
				d = DecisionDeny
			}
			if _, err := st.SetOverride(pid, cap, d, OriginUser, "", "concurrent"); err != nil {
				t.Errorf("concurrent set %s/%s: %v", pid, cap, err)
			}
		}(i)
	}
	wg.Wait()
	if st.Revision() < 32 {
		t.Fatalf("revision should reflect all mutations, got %d", st.Revision())
	}
}

func TestImportRejectsBadBundle(t *testing.T) {
	st := NewStore()
	if _, err := st.Import([]byte(`{"format":"nope"}`)); err == nil {
		t.Fatal("expected error for wrong format")
	}
	if _, err := st.Import([]byte(`{not json`)); err == nil {
		t.Fatal("expected error for invalid json")
	}
}
