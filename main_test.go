package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStageRequiresOwner(t *testing.T) {
	s := newServer()
	req := httptest.NewRequest(http.MethodPost, "/api/stage",
		strings.NewReader(`{"content":"x"}`))
	rec := httptest.NewRecorder()
	s.handleStage(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 without owner, got %d", rec.Code)
	}
}

func TestStageRecordsOwner(t *testing.T) {
	s := newServer()
	req := httptest.NewRequest(http.MethodPost, "/api/stage",
		strings.NewReader(`{"owner":"task-1","content":"x","reason":"task-cancelled"}`))
	rec := httptest.NewRecorder()
	s.handleStage(rec, req)
	if rec.Code != http.StatusCreated {
		t.Fatalf("expected 201, got %d", rec.Code)
	}
	var staged StagedContent
	if err := json.NewDecoder(rec.Body).Decode(&staged); err != nil {
		t.Fatal(err)
	}
	if staged.Owner != "task-1" {
		t.Fatalf("staged content must record its owning object, got %q", staged.Owner)
	}
}

func TestTaskCancelPublishesTerminalEvent(t *testing.T) {
	s := newServer()
	req := httptest.NewRequest(http.MethodPost, "/api/tasks",
		strings.NewReader(`{"owner":"alice"}`))
	rec := httptest.NewRecorder()
	s.handleTasks(rec, req)
	var created map[string]string
	if err := json.NewDecoder(rec.Body).Decode(&created); err != nil {
		t.Fatal(err)
	}
	s.mu.Lock()
	task := s.tasks[created["task_id"]]
	s.mu.Unlock()
	ch := task.subscribe()
	defer task.unsubscribe(ch)

	cancelReq := httptest.NewRequest(http.MethodPost,
		"/api/tasks/"+created["task_id"]+"/cancel", nil)
	s.handleTaskCancel(httptest.NewRecorder(), cancelReq)

	select {
	case ev := <-ch:
		if ev.Status != "cancelled" || ev.TaskID != created["task_id"] || ev.Owner != "alice" {
			t.Fatalf("unexpected terminal event: %+v", ev)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("expected cancelled event after cancel")
	}
}
