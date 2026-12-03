package screening

import (
	"testing"
	"time"
)

func fixedClock() (Clock, *time.Time) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	return func() time.Time { return now }, &now
}

func failingApplication() ApplicationFields {
	return ApplicationFields{
		ApplicantType:     ApplicantEnterprise,
		Region:            "offshore",
		ProjectStage:      StageCommercial,
		RegisteredCapital: 50000,
		OperatingYears:    1,
		CreditRating:      "C",
		SelfFundedRatio:   0.1,
		PriorGrantCount:   3,
		Materials:         map[string]Material{},
	}
}

func passingApplication() ApplicationFields {
	return ApplicationFields{
		ApplicantType:     ApplicantEnterprise,
		Region:            "east",
		ProjectStage:      StagePilot,
		RegisteredCapital: 2000000,
		OperatingYears:    3,
		CreditRating:      "AA",
		SelfFundedRatio:   0.5,
		PriorGrantCount:   1,
		Materials: map[string]Material{
			"business_license": {ID: "m1", Type: "business_license", ContentHash: "h1"},
			"project_plan":     {ID: "m2", Type: "project_plan", ContentHash: "h2"},
		},
	}
}

func TestEvaluateListsEveryFailingRule(t *testing.T) {
	clock, _ := fixedClock()
	registry := NewRegistry()
	engine := NewEngine(registry, clock)

	ev := engine.Evaluate(EvaluateRequest{
		ApplicationID: "app-1",
		Fields:        failingApplication(),
	})

	if ev.Eligible {
		t.Fatal("expected ineligible application")
	}
	wantFailed := map[string]bool{
		"R002": true, "R003": true, "R004": true,
		"R005": true, "R006": true, "R007": true, "R008": true, "R009": true,
	}
	if len(ev.Path.FailedRules) != len(wantFailed) {
		t.Fatalf("got %d failed rules %v, want %d", len(ev.Path.FailedRules), ev.Path.FailedRules, len(wantFailed))
	}
	for _, id := range ev.Path.FailedRules {
		if !wantFailed[id] {
			t.Errorf("unexpected failing rule %s", id)
		}
	}
	if len(ev.Results) != 9 {
		t.Fatalf("expected all 9 rules evaluated, got %d", len(ev.Results))
	}
}

func TestIncrementalRecomputeOnlyDependentRules(t *testing.T) {
	clock, _ := fixedClock()
	registry := NewRegistry()
	engine := NewEngine(registry, clock)
	fields := passingApplication()

	first := engine.Evaluate(EvaluateRequest{ApplicationID: "app-1", Fields: fields})
	if !first.Eligible {
		t.Fatalf("expected eligible, failures=%v", first.Path.FailedRules)
	}

	fields.Region = "south"
	second := engine.Evaluate(EvaluateRequest{
		ApplicationID: "app-1",
		Fields:        fields,
		ChangedFields: map[string]bool{FieldRegion: true},
	})

	if len(second.Path.RecomputedRules) != 1 || second.Path.RecomputedRules[0] != "R002" {
		t.Fatalf("only R002 should recompute, got %v", second.Path.RecomputedRules)
	}
	if len(second.Path.ReusedRules) != 8 {
		t.Fatalf("expected 8 reused rules, got %v", second.Path.ReusedRules)
	}
}

func TestManualExceptionOverridesFailureAndExpiryStopsOverride(t *testing.T) {
	clock, nowPtr := fixedClock()
	registry := NewRegistry()
	engine := NewEngine(registry, clock)
	fields := failingApplication()

	exc := ManualException{
		ID: "exc-1", RuleID: "R002", RuleVersion: 1,
		Approver: "reviewer-a", ApprovalSource: "管委会特批",
		ReferenceNo: "SP-2026-001",
		GrantedAt:   clock(), ExpiresAt: clock().Add(24 * time.Hour),
		Status: ExceptionActive,
	}

	ev := engine.Evaluate(EvaluateRequest{
		ApplicationID: "app-1", Fields: fields, Exceptions: []ManualException{exc},
	})
	if contains(ev.Path.FailedRules, "R002") {
		t.Fatal("R002 should be overridden while exception is active")
	}
	if !contains(ev.Path.OverrideRules, "R002") || !contains(ev.AppliedExceptionIDs, "exc-1") {
		t.Fatalf("override path missing, got %+v", ev.Path)
	}

	*nowPtr = exc.ExpiresAt.Add(time.Minute)
	expired := engine.Evaluate(EvaluateRequest{
		ApplicationID: "app-1", Fields: fields, Exceptions: []ManualException{exc},
	})
	if !contains(expired.Path.FailedRules, "R002") {
		t.Fatal("expired exception must stop overriding R002")
	}
	if !contains(expired.Path.ExpiredExceptions, "exc-1") {
		t.Fatalf("expired exception not recorded: %v", expired.Path.ExpiredExceptions)
	}
}

func contains(list []string, target string) bool {
	for _, item := range list {
		if item == target {
			return true
		}
	}
	return false
}
