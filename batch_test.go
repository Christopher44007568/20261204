package research

import (
	"testing"
	"time"
)

func TestBatchFinalConfirmationOutranksLateResponses(t *testing.T) {
	service, clock := newTestService()
	records := []BatchRecord{
		{ID: "r1", BusinessKey: "CMP-600", SourceVersion: "v1",
			ReceivedAt: clock.Now(), Payload: map[string]any{"price": 90}},
		{ID: "r2", BusinessKey: "CMP-600", SourceVersion: "v2",
			ReceivedAt: clock.Now().Add(time.Second), Final: true,
			Payload: map[string]any{"price": 95}},
		{ID: "r3", BusinessKey: "CMP-600", SourceVersion: "v3",
			ReceivedAt: clock.Now().Add(2 * time.Second), Payload: map[string]any{"price": 80}},
	}
	result, err := service.ProcessBatch(records)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Records) != 3 {
		t.Fatalf("unexpected result count: %+v", result.Records)
	}
	if result.Records[2].Outcome != BatchArchivedAfterConfirmation || result.Records[2].Applied {
		t.Fatalf("late response should only be archived: %+v", result.Records[2])
	}
	state, err := service.GetBatchState("CMP-600")
	if err != nil {
		t.Fatal(err)
	}
	if !state.Confirmed || state.RecordID != "r2" || state.SourceVersion != "v2" {
		t.Fatalf("final confirmation did not remain current: %+v", state)
	}

	// A later batch call must also be unable to overwrite a final confirmation.
	_, err = service.ProcessBatch([]BatchRecord{{
		ID: "r4", BusinessKey: "CMP-600", SourceVersion: "v4", ReceivedAt: clock.Now(),
	}})
	if err != nil {
		t.Fatal(err)
	}
	state, _ = service.GetBatchState("CMP-600")
	if state.RecordID != "r2" || len(state.Archived) < 2 {
		t.Fatalf("later response overwrote final confirmation: %+v", state)
	}
}

func TestExpiredBatchResultsAreArchiveOnly(t *testing.T) {
	service, clock := newTestService()
	result, err := service.ProcessBatch([]BatchRecord{
		{ID: "old", BusinessKey: "CMP-601", Expired: true,
			ReceivedAt: clock.Now(), Payload: map[string]any{"price": 70}},
		{ID: "fresh", BusinessKey: "CMP-601", Final: true,
			ReceivedAt: clock.Now(), Payload: map[string]any{"price": 75}},
	})
	if err != nil {
		t.Fatal(err)
	}
	if result.Records[0].Outcome != BatchArchivedExpired || result.Records[0].Applied {
		t.Fatalf("expired result must not be applied: %+v", result.Records[0])
	}
	state, err := service.GetBatchState("CMP-601")
	if err != nil {
		t.Fatal(err)
	}
	if !state.Confirmed || state.RecordID != "fresh" || len(state.Archived) != 1 {
		t.Fatalf("unexpected batch state: %+v", state)
	}
}
