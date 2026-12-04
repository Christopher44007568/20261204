package protocol

import "testing"

func TestSamplesAreWellFormed(t *testing.T) {
	samples := Samples()
	if len(samples) < 6 {
		t.Fatalf("expected at least 6 samples, got %d", len(samples))
	}
	seen := map[string]bool{}
	var legacy *Sample
	for i := range samples {
		s := &samples[i]
		if s.ID == "" || s.Name == "" || s.MessageType == "" || s.CapturedVersion == "" {
			t.Errorf("sample %d missing identity fields: %+v", i, s)
		}
		if seen[s.ID] {
			t.Errorf("duplicate sample id %s", s.ID)
		}
		seen[s.ID] = true
		if s.Direction != "request" && s.Direction != "response" {
			t.Errorf("sample %s has bad direction %q", s.ID, s.Direction)
		}
		if s.Payload == nil {
			t.Errorf("sample %s has nil payload", s.ID)
		}
		if s.ID == "smp-echo-response-legacy" {
			legacy = s
		}
	}
	if legacy == nil {
		t.Fatal("expected legacy v0.9 echo sample for compatibility demos")
	}
	if _, ok := legacy.Payload["result"]; !ok {
		t.Error("legacy sample should keep the old `result` field")
	}
}

func TestTimeoutRecordsAreTimedOut(t *testing.T) {
	records := TimeoutRecords()
	if len(records) < 3 {
		t.Fatalf("expected at least 3 timeout records, got %d", len(records))
	}
	seen := map[string]bool{}
	for _, r := range records {
		if r.ID == "" || r.RequestID == "" || r.SentAt == "" {
			t.Errorf("timeout record missing fields: %+v", r)
		}
		if seen[r.ID] {
			t.Errorf("duplicate timeout record id %s", r.ID)
		}
		seen[r.ID] = true
		if r.Outcome != "timeout" {
			t.Errorf("record %s outcome = %q, want timeout", r.ID, r.Outcome)
		}
		if r.TimeoutMS <= 0 {
			t.Errorf("record %s has non-positive timeout %d", r.ID, r.TimeoutMS)
		}
	}
}

func TestInfoMarksFrontendDecisions(t *testing.T) {
	info := Info()
	if !info.LocalOnly || !info.DecisionInFrontend {
		t.Fatalf("service info must declare local-only frontend decisions: %+v", info)
	}
	if len(info.Provides) != 2 {
		t.Fatalf("unexpected provides: %v", info.Provides)
	}
}
