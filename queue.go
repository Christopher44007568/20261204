package main

import (
	"context"
	"log"
	"sync"
)

// Queue processes isolation tasks with a fixed worker pool. Each task is
// sanitized independently: a failure or panic in one task never blocks
// the others or the workers themselves.
type Queue struct {
	store     *Store
	sanitizer *Sanitizer
	jobs      chan string
	wg        sync.WaitGroup
}

func NewQueue(store *Store, sanitizer *Sanitizer) *Queue {
	return &Queue{
		store:     store,
		sanitizer: sanitizer,
		jobs:      make(chan string, 64),
	}
}

// Start launches the worker pool.
func (q *Queue) Start(workers int) {
	if workers < 1 {
		workers = 1
	}
	for i := 0; i < workers; i++ {
		q.wg.Add(1)
		go q.worker()
	}
}

// Stop waits for in-flight tasks and returns after workers exit.
func (q *Queue) Stop() {
	close(q.jobs)
	q.wg.Wait()
}

// Submit enqueues a task for sanitization.
func (q *Queue) Submit(taskID string) {
	q.jobs <- taskID
}

func (q *Queue) worker() {
	defer q.wg.Done()
	for taskID := range q.jobs {
		q.process(taskID)
	}
}

// process sanitizes exactly one task and records the outcome on that task.
func (q *Queue) process(taskID string) {
	defer func() {
		if r := recover(); r != nil {
			log.Printf("queue: panic while sanitizing %s: %v", taskID, r)
			q.store.mu.Lock()
			if t, ok := q.store.tasks[taskID]; ok {
				t.Sanitize = SanitizeFailed
				t.SanitizeErr = "internal sanitizer panic"
				q.store.touch(t)
			}
			q.store.mu.Unlock()
		}
	}()
	q.store.mu.Lock()
	t, ok := q.store.tasks[taskID]
	if !ok || t.Sanitize != SanitizePending {
		q.store.mu.Unlock()
		return
	}
	t.Sanitize = SanitizeRunning
	q.store.touch(t)
	raw, ctype := t.Raw, t.Type
	q.store.mu.Unlock()

	ctx, cancel := context.WithTimeout(context.Background(), q.sanitizer.Timeout)
	preview, err := q.sanitizer.Sanitize(ctx, ctype, raw)
	cancel()

	q.store.mu.Lock()
	defer q.store.mu.Unlock()
	t, ok = q.store.tasks[taskID]
	if !ok {
		return
	}
	if err != nil {
		t.Sanitize = SanitizeFailed
		t.SanitizeErr = err.Error()
	} else {
		t.Sanitize = SanitizeDone
		t.Preview = preview
	}
	q.store.touch(t)
}
