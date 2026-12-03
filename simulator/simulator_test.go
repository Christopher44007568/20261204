package simulator

import (
	"context"
	"sync"
	"testing"

	"recttrack/api"
)

func TestEmptyResultSamples(t *testing.T) {
	sim := New(nil)
	ctx := context.Background()

	resp, err := sim.ListActivities(ctx, "unknown-session")
	if err != nil {
		t.Fatalf("list activities: %v", err)
	}
	if !resp.Empty || resp.Total != 0 || len(resp.Data) != 0 {
		t.Fatalf("expected empty sample, got %+v", resp)
	}

	taskResp, err := sim.ListTasks(ctx, "unknown-session", "act-x")
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if !taskResp.Empty || taskResp.Total != 0 {
		t.Fatalf("expected empty task sample, got %+v", taskResp)
	}
}

func TestSessionIsolation(t *testing.T) {
	sim := New(nil)
	ctx := context.Background()
	sim.SeedActivities("session-a", api.ActivityRecord{ID: "a1", Title: "A 活动"})
	sim.SeedActivities("session-b", api.ActivityRecord{ID: "b1", Title: "B 活动"})

	respA, err := sim.ListActivities(ctx, "session-a")
	if err != nil {
		t.Fatalf("list a: %v", err)
	}
	respB, err := sim.ListActivities(ctx, "session-b")
	if err != nil {
		t.Fatalf("list b: %v", err)
	}
	if len(respA.Data) != 1 || respA.Data[0].ID != "a1" {
		t.Fatalf("session A leaked data: %+v", respA.Data)
	}
	if len(respB.Data) != 1 || respB.Data[0].ID != "b1" {
		t.Fatalf("session B leaked data: %+v", respB.Data)
	}

	if _, err := sim.UploadEvidence(ctx, "session-a", api.EvidenceRecord{TaskID: "a1", Kind: "report"}); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if sim.EvidenceCount("session-a") != 1 {
		t.Fatal("session A should hold one evidence")
	}
	if sim.EvidenceCount("session-b") != 0 {
		t.Fatal("session B must stay isolated from session A uploads")
	}
}

func TestConcurrentSessionsDoNotInterfere(t *testing.T) {
	sim := New(nil)
	ctx := context.Background()
	const goroutines = 50
	const iterations = 40

	var wg sync.WaitGroup
	for g := 0; g < goroutines; g++ {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sessionID := sessionName(idx % 4)
			for i := 0; i < iterations; i++ {
				if _, err := sim.UploadEvidence(ctx, sessionID,
					api.EvidenceRecord{TaskID: "task", Kind: "report"}); err != nil {
					t.Errorf("upload: %v", err)
					return
				}
				if _, err := sim.ListActivities(ctx, sessionID); err != nil {
					t.Errorf("list: %v", err)
					return
				}
			}
		}(g)
	}
	wg.Wait()

	for s := 0; s < 4; s++ {
		want := (goroutines / 4) * iterations
		if s < goroutines%4 {
			want += iterations
		}
		if got := sim.EvidenceCount(sessionName(s)); got != want {
			t.Fatalf("session %s count = %d, want %d", sessionName(s), got, want)
		}
	}
}

func sessionName(i int) string {
	return "session-" + string(rune('a'+i))
}
