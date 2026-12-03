package loan

import (
	"errors"
	"strconv"
	"sync"
	"testing"
)

// Parallel writers race on the base version. Exactly one commit per
// accepted version wins; losers get ErrConflict and the stored snapshot is
// always internally consistent (exhibits and requirements recomputed together).
func TestConcurrentWrites_NeverSplitVersions(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-c", []Exhibit{painting("e0", TransportLand)})

	const writers = 20
	var wg sync.WaitGroup
	successes := make(chan int, writers)
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			exhibit := ceramic(exhibitID(i), TransportAir)
			updated, err := svc.AddExhibit("app-c", app.Version, exhibit)
			if err != nil {
				if !errors.Is(err, ErrConflict) {
					t.Errorf("writer %d unexpected error: %v", i, err)
				}
				return
			}
			successes <- updated.Version
		}(i)
	}
	wg.Wait()
	close(successes)

	seen := map[int]bool{}
	for version := range successes {
		if seen[version] {
			t.Fatalf("version %d committed twice", version)
		}
		seen[version] = true
	}

	final, err := svc.GetApplication("app-c")
	if err != nil {
		t.Fatal(err)
	}
	// Every successful commit added exactly one exhibit atomically.
	wantExhibits := 1 + len(seen)
	if len(final.Exhibits) != wantExhibits {
		t.Fatalf("expected %d exhibits, got %d", wantExhibits, len(final.Exhibits))
	}
	// Requirements must match a full recompute of the final exhibit set.
	mats, signs := svc.rules.recompute(final.Exhibits)
	if len(mats) != len(final.Materials) || len(signs) != len(final.Countersigns) {
		t.Fatalf("recomputed requirements diverge: mats %d/%d signs %d/%d",
			len(final.Materials), len(mats), len(final.Countersigns), len(signs))
	}
	// Version advances exactly once per accepted commit.
	if final.Version != len(seen) {
		t.Fatalf("version %d does not match accepted commits %d", final.Version, len(seen))
	}
}

func exhibitID(i int) string {
	return "ex" + strconv.Itoa(i)
}
