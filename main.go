// Command demoviewer serves the embeddable code demo viewer and a
// cancellable interface simulator that emits an agreed event schema.
package main

import (
	"context"
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"os"
	"strings"
	"sync"
	"time"
)

// Event is the agreed field set emitted by the interface simulator.
type Event struct {
	TaskID  string `json:"task_id"`
	Owner   string `json:"owner"`
	Seq     int    `json:"seq"`
	Status  string `json:"status"` // running | done | cancelled
	Message string `json:"message"`
	TS      int64  `json:"ts"`
}

// StagedContent is content parked inside the embeddable demo. It must
// always record the object it belongs to (Owner).
type StagedContent struct {
	ID      string `json:"id"`
	Owner   string `json:"owner"`
	Content string `json:"content"`
	Reason  string `json:"reason"`
	TS      int64  `json:"ts"`
}

type task struct {
	id     string
	owner  string
	cancel context.CancelFunc

	mu     sync.Mutex
	subs   map[chan Event]struct{}
	status string
}

func (t *task) publish(ev Event) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.status = ev.Status
	for ch := range t.subs {
		select {
		case ch <- ev:
		default: // drop for slow consumers; never block the simulator
		}
	}
}

func (t *task) subscribe() chan Event {
	ch := make(chan Event, 32)
	t.mu.Lock()
	t.subs[ch] = struct{}{}
	t.mu.Unlock()
	return ch
}

func (t *task) unsubscribe(ch chan Event) {
	t.mu.Lock()
	delete(t.subs, ch)
	t.mu.Unlock()
}

func (t *task) currentStatus() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.status
}

type server struct {
	mu       sync.Mutex
	tasks    map[string]*task
	staged   []StagedContent
	seqTask  int
	seqStage int
}

func newServer() *server {
	return &server{tasks: make(map[string]*task)}
}

// runSimulator emits agreed-field events until it finishes or the task
// context is cancelled. Each task is independently cancellable.
func runSimulator(t *task, ctx context.Context) {
	tick := time.NewTicker(400 * time.Millisecond)
	defer tick.Stop()
	seq := 0
	for {
		select {
		case <-ctx.Done():
			t.publish(Event{TaskID: t.id, Owner: t.owner, Seq: seq,
				Status: "cancelled", Message: "task cancelled by user",
				TS: time.Now().UnixMilli()})
			return
		case <-tick.C:
			seq++
			status := "running"
			msg := fmt.Sprintf("simulated payload chunk %d", seq)
			if seq >= 20 {
				status = "done"
				msg = "simulation complete"
			}
			t.publish(Event{TaskID: t.id, Owner: t.owner, Seq: seq,
				Status: status, Message: msg, TS: time.Now().UnixMilli()})
			if status == "done" {
				return
			}
		}
	}
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(code)
	_ = json.NewEncoder(w).Encode(v)
}

// handleTasks creates a new independently cancellable simulator task.
// POST /api/tasks  {"owner":"..."}
func (s *server) handleTasks(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	var req struct {
		Owner string `json:"owner"`
	}
	_ = json.NewDecoder(r.Body).Decode(&req)
	if strings.TrimSpace(req.Owner) == "" {
		req.Owner = "anonymous"
	}
	s.mu.Lock()
	s.seqTask++
	id := fmt.Sprintf("task-%d", s.seqTask)
	ctx, cancel := context.WithCancel(context.Background())
	t := &task{id: id, owner: req.Owner, cancel: cancel,
		subs: make(map[chan Event]struct{}), status: "running"}
	s.tasks[id] = t
	s.mu.Unlock()
	go runSimulator(t, ctx)
	writeJSON(w, http.StatusCreated, map[string]string{"task_id": id, "owner": t.owner})
}

// handleTaskCancel cancels one task without affecting others.
// POST /api/tasks/{id}/cancel
func (s *server) handleTaskCancel(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
		return
	}
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/tasks/"), "/cancel")
	s.mu.Lock()
	t, ok := s.tasks[id]
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
		return
	}
	t.cancel()
	writeJSON(w, http.StatusOK, map[string]string{"task_id": id, "status": "cancelling"})
}

// handleTaskEvents streams agreed-field events as Server-Sent Events.
// GET /api/tasks/{id}/events
func (s *server) handleTaskEvents(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSuffix(strings.TrimPrefix(r.URL.Path, "/api/tasks/"), "/events")
	s.mu.Lock()
	t, ok := s.tasks[id]
	s.mu.Unlock()
	if !ok {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "task not found"})
		return
	}
	flusher, ok := w.(http.Flusher)
	if !ok {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "streaming unsupported"})
		return
	}
	w.Header().Set("Content-Type", "text/event-stream")
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("Connection", "keep-alive")
	ch := t.subscribe()
	defer t.unsubscribe(ch)
	if status := t.currentStatus(); status == "done" || status == "cancelled" {
		// 任务已终结：立即补发终态事件，避免订阅者空等。
		data, _ := json.Marshal(Event{TaskID: t.id, Owner: t.owner,
			Status: status, Message: "task already " + status, TS: time.Now().UnixMilli()})
		fmt.Fprintf(w, "data: %s\n\n", data)
		flusher.Flush()
		return
	}
	for {
		select {
		case <-r.Context().Done():
			return
		case ev := <-ch:
			data, _ := json.Marshal(ev)
			fmt.Fprintf(w, "data: %s\n\n", data)
			flusher.Flush()
			if ev.Status == "done" || ev.Status == "cancelled" {
				return
			}
		}
	}
}

// handleStage stores or lists staged demo content. Staged content must
// record the object it belongs to; requests without an owner are rejected.
// POST /api/stage {"owner":"...","content":"...","reason":"..."}
// GET  /api/stage
func (s *server) handleStage(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodGet:
		s.mu.Lock()
		out := append([]StagedContent(nil), s.staged...)
		s.mu.Unlock()
		writeJSON(w, http.StatusOK, out)
	case http.MethodPost:
		var req StagedContent
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid json"})
			return
		}
		if strings.TrimSpace(req.Owner) == "" {
			writeJSON(w, http.StatusBadRequest,
				map[string]string{"error": "owner is required: staged content must record its owning object"})
			return
		}
		s.mu.Lock()
		s.seqStage++
		req.ID = fmt.Sprintf("stage-%d", s.seqStage)
		req.TS = time.Now().UnixMilli()
		s.staged = append(s.staged, req)
		s.mu.Unlock()
		writeJSON(w, http.StatusCreated, req)
	default:
		writeJSON(w, http.StatusMethodNotAllowed, map[string]string{"error": "method not allowed"})
	}
}

func main() {
	s := newServer()
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/tasks", s.handleTasks)
	mux.HandleFunc("POST /api/tasks/", s.handleTaskCancel) // /api/tasks/{id}/cancel
	mux.HandleFunc("GET /api/tasks/", s.handleTaskEvents)  // /api/tasks/{id}/events
	mux.HandleFunc("/api/stage", s.handleStage)
	mux.Handle("/", http.FileServer(http.Dir("static")))
	addr := ":" + getenv("PORT", "8090")
	log.Printf("demo viewer listening on http://localhost%s", addr)
	log.Fatal(http.ListenAndServe(addr, mux))
}

func getenv(key, fallback string) string {
	if v := strings.TrimSpace(os.Getenv(key)); v != "" {
		return v
	}
	return fallback
}
