package trace

import "testing"

func TestAppendAssignsSeqAndLastFor(t *testing.T) {
	s := NewStore(10)
	e1 := s.Append(Event{Kind: "input", InstanceID: "inst-1", Object: "a"})
	e2 := s.Append(Event{Kind: "terminate", InstanceID: "inst-1", Detail: "crash"})
	s.Append(Event{Kind: "input", InstanceID: "inst-2", Object: "b"})
	if e1.Seq != 1 || e2.Seq != 2 {
		t.Fatalf("seq not assigned: %d %d", e1.Seq, e2.Seq)
	}
	last, ok := s.LastFor("inst-1")
	if !ok || last.Kind != "terminate" {
		t.Fatalf("LastFor should find terminate, got %+v ok=%v", last, ok)
	}
	if _, ok := s.LastFor("nope"); ok {
		t.Fatal("unknown instance must miss")
	}
}

func TestBoundedCapacity(t *testing.T) {
	s := NewStore(3)
	for i := 0; i < 10; i++ {
		s.Append(Event{Kind: "input", InstanceID: "x"})
	}
	if got := len(s.List(0)); got != 3 {
		t.Fatalf("store must be bounded to 3, got %d", got)
	}
	if got := len(s.List(2)); got != 2 {
		t.Fatalf("limit not applied, got %d", got)
	}
}
