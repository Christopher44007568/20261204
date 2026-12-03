package domain

import "testing"

func newItem(id string, reviewers ...string) *Item {
	it := &Item{ID: id, Title: id, Opinions: map[string]*Opinion{}}
	for _, r := range reviewers {
		it.Opinions[r] = &Opinion{Reviewer: r, Versions: []OpinionVersion{}}
	}
	return it
}

func record(it *Item, reviewer string, d Decision) {
	op := it.Opinions[reviewer]
	ver := OpinionVersion{Seq: len(op.Versions) + 1, Reviewer: reviewer, Decision: d}
	op.Versions = append(op.Versions, ver)
	cur := ver
	op.Current = &cur
}

func withdraw(it *Item, reviewer string) {
	op := it.Opinions[reviewer]
	cur := *op.Current
	cur.Withdrawn = true
	op.Versions[len(op.Versions)-1] = cur
	op.Current = &cur
}

func TestUnanimousApproveIsResolvedAndPassed(t *testing.T) {
	it := newItem("i1", "alice", "bob")
	record(it, "alice", DecisionApprove)
	record(it, "bob", DecisionApprove)

	s := ComputeItem(it)
	if s.Status != StatusResolved || !s.Passed {
		t.Fatalf("got status=%s passed=%v", s.Status, s.Passed)
	}
	if s.ApproveCount != 2 || s.EffectiveCount != 2 {
		t.Fatalf("unexpected counts: %+v", s)
	}
}

func TestWithdrawApprovalDropsPassedButKeepsHistory(t *testing.T) {
	it := newItem("i1", "alice", "bob")
	record(it, "alice", DecisionApprove)
	record(it, "bob", DecisionApprove)
	if !ComputeItem(it).Passed {
		t.Fatal("precondition: should pass before withdrawal")
	}

	withdraw(it, "alice")

	if len(it.Opinions["alice"].Versions) != 1 {
		t.Fatal("history must be retained after withdrawal")
	}
	s := ComputeItem(it)
	if s.Passed {
		t.Fatal("withdrawn approval must not keep passed state")
	}
	if s.Status != StatusPending || s.WithdrawnCount != 1 || s.EffectiveCount != 1 {
		t.Fatalf("unexpected summary after withdrawal: %+v", s)
	}
}

func TestConflictIsPairedAndNotPassed(t *testing.T) {
	it := newItem("i1", "alice", "bob", "carol")
	record(it, "alice", DecisionApprove)
	record(it, "bob", DecisionReject)
	record(it, "carol", DecisionApprove)

	s := ComputeItem(it)
	if s.Status != StatusConflict || s.Passed {
		t.Fatalf("got status=%s passed=%v", s.Status, s.Passed)
	}
	// alice-bob 与 bob-carol 两对冲突，并列展示。
	if len(s.Conflicts) != 2 {
		t.Fatalf("want 2 conflict pairs, got %d", len(s.Conflicts))
	}
}

func TestSupplementStatus(t *testing.T) {
	it := newItem("i1", "alice", "bob")
	record(it, "alice", DecisionSupplement)
	record(it, "bob", DecisionSupplement)

	s := ComputeItem(it)
	if s.Status != StatusSupplement || s.Passed {
		t.Fatalf("got status=%s passed=%v", s.Status, s.Passed)
	}
}

func TestSupplementMixedWithApproveIsConflict(t *testing.T) {
	it := newItem("i1", "alice", "bob")
	record(it, "alice", DecisionSupplement)
	record(it, "bob", DecisionApprove)

	if s := ComputeItem(it); s.Status != StatusConflict {
		t.Fatalf("got status=%s", s.Status)
	}
}

func TestUnanimousReject(t *testing.T) {
	it := newItem("i1", "alice", "bob")
	record(it, "alice", DecisionReject)
	record(it, "bob", DecisionReject)

	s := ComputeItem(it)
	if s.Status != StatusRejected || s.Passed {
		t.Fatalf("got status=%s passed=%v", s.Status, s.Passed)
	}
}

func TestComputeAllGroups(t *testing.T) {
	a := newItem("a", "r1")
	record(a, "r1", DecisionApprove)
	b := newItem("b", "r1")

	summary := ComputeAll([]*Item{b, a})
	if summary.Total != 2 || summary.Passed != 1 {
		t.Fatalf("unexpected summary: %+v", summary)
	}
	if summary.Counts[StatusResolved] != 1 || summary.Counts[StatusPending] != 1 {
		t.Fatalf("unexpected group counts: %+v", summary.Counts)
	}
}
