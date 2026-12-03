package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"testing"

	"museoloan/loan"
)

type switchableDownstream struct {
	fail bool
}

func (d *switchableDownstream) CheckRegistry(*loan.Application) error {
	if d.fail {
		return loan.DependencyFailure(errors.New("registry offline"))
	}
	return nil
}
func (d *switchableDownstream) ScoreRisk(*loan.Application) error         { return nil }
func (d *switchableDownstream) RouteCountersigns(*loan.Application) error { return nil }
func (d *switchableDownstream) PersistSubmission(*loan.Application) error { return nil }

// A failed dependency returns HTTP 202 with a recovery task; after the
// dependency recovers, the recover endpoint commits the submission.
func TestEndToEnd_SubmitRecoveryLoop(t *testing.T) {
	down := &switchableDownstream{fail: true}
	svc := loan.NewService().WithDownstream(down)
	server := httptest.NewServer(NewServer(svc).Handler())
	defer server.Close()

	client := NewClient(server.URL, DefaultRetryConfig())
	ctx := context.Background()

	if _, err := client.CreateApplication(ctx, "app-rec", []ExhibitInput{{
		ID: "e1", Title: "Scroll", Category: "manuscript", Transports: []string{"sea"},
	}}); err != nil {
		t.Fatalf("create: %v", err)
	}

	blocked, err := client.Submit(ctx, "app-rec", 0, "submit-rec-1")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if !blocked.Blocked {
		t.Fatal("expected blocked submission")
	}
	var task loan.RecoveryTask
	if err := json.Unmarshal(blocked.Task, &task); err != nil {
		t.Fatal(err)
	}
	if task.FailedStep != loan.StepRegistryCheck {
		t.Fatalf("unexpected failed step: %s", task.FailedStep)
	}

	// The application remains a draft at version 0.
	raw, err := client.GetPayload(ctx, "app-rec", 0)
	if err != nil {
		t.Fatalf("payload while blocked: %v", err)
	}
	var payload loan.Payload
	_ = json.Unmarshal(raw, &payload)
	if payload.Status != loan.StatusDraft {
		t.Fatalf("blocked submit must keep draft status, got %s", payload.Status)
	}

	down.fail = false
	recovered, err := client.RecoverTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if recovered.Blocked {
		t.Fatal("recovery should succeed after dependency repair")
	}
	var app loan.Application
	if err := json.Unmarshal(recovered.App, &app); err != nil {
		t.Fatal(err)
	}
	if app.Status != loan.StatusSubmitted || app.Version != 1 {
		t.Fatalf("recovered application should be submitted at v1, got %s v%d", app.Status, app.Version)
	}
}
