package sim

import (
	"encoding/json"
	"testing"
)

func TestDeterministicSameInputs(t *testing.T) {
	s := New(42, "v1")
	req := Request{Object: "order", Conditions: "status=open"}
	_, b1 := s.Query(req)
	_, b2 := s.Query(req)
	var r1, r2 Response
	if err := json.Unmarshal(b1, &r1); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b2, &r2); err != nil {
		t.Fatal(err)
	}
	if r1.Value != r2.Value {
		t.Fatalf("same input must give same value: %d != %d", r1.Value, r2.Value)
	}
}

func TestModeSwitch(t *testing.T) {
	s := New(1, "v1")
	s.SetMode(ModeFailing)
	status, _ := s.Query(Request{Object: "a"})
	if status != 500 {
		t.Fatalf("failing mode should return 500, got %d", status)
	}
	s.SetMode(ModeHealthy)
	status, _ = s.Query(Request{Object: "a"})
	if status != 200 {
		t.Fatalf("healthy mode should return 200, got %d", status)
	}
}

func TestReplayReturnsIdenticalBody(t *testing.T) {
	s := New(7, "v1")
	status1, body1 := s.Query(Request{Object: "x", Conditions: "k=1"})
	var r Response
	if err := json.Unmarshal(body1, &r); err != nil {
		t.Fatal(err)
	}
	s.SetMode(ModeFailing) // replay must ignore current mode
	status2, body2, ok := s.Replay(r.Seq)
	if !ok {
		t.Fatal("replay should find seq")
	}
	if status1 != status2 || string(body1) != string(body2) {
		t.Fatalf("replay mismatch: %d/%s vs %d/%s", status1, body1, status2, body2)
	}
	if _, _, ok := s.Replay(9999); ok {
		t.Fatal("unknown seq must not replay")
	}
}
