package embedgroup

import "testing"

func TestRoundsHaveIndependentIdentityAndViewsSync(t *testing.T) {
	service := New()

	first := service.StartRun(map[string]any{"step": "a"})
	second := service.StartRun(map[string]any{"step": "b"})

	if first.ID == second.ID {
		t.Fatal("each round must have an independent run identity")
	}
	if second.Round != first.Round+1 {
		t.Fatalf("round should increment: %d then %d", first.Round, second.Round)
	}

	if _, err := service.UpdateState(second.ID, map[string]any{"step": "b2"}); err != nil {
		t.Fatalf("update state: %v", err)
	}

	left := service.View()
	right := service.View()
	if left.Version != right.Version {
		t.Fatal("both views must read the same version")
	}
	if left.ActiveRunID != second.ID || right.ActiveRunID != second.ID {
		t.Fatal("both views must point at the active run")
	}
	if len(left.Runs) != 2 || len(right.Runs) != 2 {
		t.Fatal("both views must list every execution round")
	}
	latest := left.Runs[1]
	if latest.State["step"] != "b2" || latest.Version != left.Version {
		t.Fatal("synced view must reflect the latest state and version")
	}
}

func TestErrorCandidatePreservesRequestIdentity(t *testing.T) {
	service := New()
	run := service.StartRun(nil)

	candidate, err := service.AddErrorCandidate(run.ID, "req_42", "download", "E_IO", "write failed")
	if err != nil {
		t.Fatalf("add candidate: %v", err)
	}
	if candidate.RequestID != "req_42" {
		t.Fatalf("candidate must keep original request id, got %s", candidate.RequestID)
	}
	if _, err := service.AddErrorCandidate(run.ID, "req_42", "download", "E_IO", "dup"); err != ErrCandidateExists {
		t.Fatalf("duplicate candidate should be rejected, got %v", err)
	}

	listed, err := service.Candidates(run.ID)
	if err != nil {
		t.Fatalf("list candidates: %v", err)
	}
	if len(listed) != 1 || listed[0].RequestID != "req_42" {
		t.Fatalf("expected one candidate preserving req_42, got %+v", listed)
	}
}

func TestDraftOwnershipAndContinuation(t *testing.T) {
	service := New()
	draft := service.CreateDraft("owner_7", "embed-group work", "first chunk")

	if draft.OwnerID != "owner_7" {
		t.Fatal("draft must be tagged with its owner")
	}
	if _, err := service.ContinueDraft(draft.ID, "intruder_9", "nope"); err != ErrNotDraftOwner {
		t.Fatalf("non-owner continuation must fail, got %v", err)
	}

	continued, err := service.ContinueDraft(draft.ID, "owner_7", "second chunk")
	if err != nil {
		t.Fatalf("owner continuation: %v", err)
	}
	if !continued.Continued || continued.Payload != "first chunk\nsecond chunk" {
		t.Fatalf("owner should be able to continue the draft, got %+v", continued)
	}

	view := service.View()
	if len(view.Drafts) != 1 || view.Drafts[0].ID != draft.ID {
		t.Fatal("draft must appear in the synchronized view")
	}
}

func TestFinishRunAndNotFound(t *testing.T) {
	service := New()
	run := service.StartRun(nil)

	finished, err := service.FinishRun(run.ID)
	if err != nil {
		t.Fatalf("finish: %v", err)
	}
	if finished.Status != RunDone {
		t.Fatalf("expected done status, got %s", finished.Status)
	}
	if _, err := service.GetRun("run_missing"); err != ErrRunNotFound {
		t.Fatalf("expected ErrRunNotFound, got %v", err)
	}
	if _, err := service.ContinueDraft("draft_missing", "x", ""); err != ErrDraftNotFound {
		t.Fatalf("expected ErrDraftNotFound, got %v", err)
	}
}
