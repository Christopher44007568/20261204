package loan

import (
	"errors"
	"fmt"
)

// Pipeline step names. Failures are reported with these stable identifiers.
const (
	StepRegistryCheck    = "registry_check"
	StepRiskScoring      = "risk_scoring"
	StepCountersignRoute = "countersign_routing"
	StepSubmissionStore  = "submission_persistence"
)

// SubmitResult is returned by Submit and RecoverTask.
type SubmitResult struct {
	// Task is non-nil when the operation was parked in the recovery queue.
	Task *RecoveryTask
	// App is non-nil on a successful submit.
	App *Application
}

// Blocked reports whether the operation is waiting in the recovery queue.
func (r SubmitResult) Blocked() bool { return r.Task != nil }

// idempotent replays the recorded outcome (including parked recovery
// tasks) for repeated keys, so local retries never apply a mutation twice
// and never enqueue duplicate recovery tasks. An empty key bypasses the cache.
func (s *Service) idempotent(appID, key, op string, run func() (*Application, *RecoveryTask, error)) (*Application, *RecoveryTask, error) {
	if key == "" {
		return run()
	}
	cacheKey := op + ":" + appID + ":" + key
	s.mu.Lock()
	if recorded, ok := s.idem[cacheKey]; ok {
		s.mu.Unlock()
		return recorded.app, recorded.task, recorded.err
	}
	s.mu.Unlock()

	app, task, err := run()

	s.mu.Lock()
	rec := idemRecord{app: app, task: task, err: err}
	if err == nil {
		rec.status = "ok"
	} else {
		rec.status = "error"
	}
	s.idem[cacheKey] = rec
	s.mu.Unlock()
	return app, task, err
}

// Submit runs the multi-step submission pipeline. Any step whose
// dependency cannot be satisfied parks the whole operation in the
// recovery queue with the failing step recorded; the application version
// only advances when the atomic commit itself succeeds.
func (s *Service) Submit(id string, baseVersion int, idempotencyKey string) (SubmitResult, error) {
	app, task, err := s.idempotent(id, idempotencyKey, "submit", func() (*Application, *RecoveryTask, error) {
		app, err := s.repo.Get(id)
		if err != nil {
			return nil, nil, err
		}
		if app.Version != baseVersion {
			return nil, nil, fmt.Errorf("%w: submit built on version %d, current version %d", ErrConflict, baseVersion, app.Version)
		}
		if app.Status != StatusDraft {
			return nil, nil, fmt.Errorf("%w: only draft applications can be submitted", ErrState)
		}

		if err := s.down.CheckRegistry(app); err != nil {
			return nil, s.recovery.enqueue(id, "submit", baseVersion, StepRegistryCheck, err, idempotencyKey, s.now()), nil
		}
		if err := s.down.ScoreRisk(app); err != nil {
			return nil, s.recovery.enqueue(id, "submit", baseVersion, StepRiskScoring, err, idempotencyKey, s.now()), nil
		}
		if err := s.down.RouteCountersigns(app); err != nil {
			return nil, s.recovery.enqueue(id, "submit", baseVersion, StepCountersignRoute, err, idempotencyKey, s.now()), nil
		}

		committed, err := s.repo.Commit(id, baseVersion, func(working *Application) error {
			if working.Status != StatusDraft {
				return fmt.Errorf("%w: only draft applications can be submitted", ErrState)
			}
			if err := s.down.PersistSubmission(working); err != nil {
				return err
			}
			working.Status = StatusSubmitted
			return nil
		}, s.now())
		if err != nil {
			if failed, ok := dependencyFailure(err); ok {
				return nil, s.recovery.enqueue(id, "submit", baseVersion, StepSubmissionStore, failed, idempotencyKey, s.now()), nil
			}
			return nil, nil, err
		}
		return committed, nil, nil
	})
	if err != nil {
		return SubmitResult{}, err
	}
	return SubmitResult{App: app, Task: task}, nil
}

// dependencyFailure marks an error as an unsatisfied external dependency
// (recoverable) rather than a validation or state error.
type dependencyError struct{ cause error }

func (e dependencyError) Error() string { return e.cause.Error() }
func (e dependencyError) Unwrap() error { return e.cause }

// DependencyFailure wraps an external-step failure so the pipeline parks
// the operation instead of returning a hard error.
func DependencyFailure(err error) error {
	if err == nil {
		return nil
	}
	return dependencyError{cause: err}
}

func dependencyFailure(err error) (error, bool) {
	var dep dependencyError
	if errors.As(err, &dep) {
		return dep.cause, true
	}
	return nil, false
}

// RecoverTask retries a parked operation from its recorded failed step.
// If the application moved on while it was queued, the stale base version
// is rejected with ErrConflict rather than overwriting newer edits.
func (s *Service) RecoverTask(taskID string) (SubmitResult, error) {
	task, err := s.GetRecoveryTask(taskID)
	if err != nil {
		return SubmitResult{}, err
	}
	if task.Status != TaskPending {
		return SubmitResult{}, fmt.Errorf("%w: %s", ErrRecoveryDone, taskID)
	}

	app, err := s.repo.Get(task.ApplicationID)
	if err != nil {
		return SubmitResult{}, err
	}
	if app.Version != task.BaseVersion {
		return SubmitResult{}, fmt.Errorf("%w: recovery task %s targets version %d, current version %d",
			ErrConflict, taskID, task.BaseVersion, app.Version)
	}

	var outcome SubmitResult
	switch task.Op {
	case "submit":
		outcome, err = s.recoverSubmit(task, app)
	default:
		return SubmitResult{}, fmt.Errorf("%w: unknown operation %q", ErrValidation, task.Op)
	}
	if err != nil {
		return SubmitResult{}, err
	}
	if !outcome.Blocked() && outcome.App != nil {
		s.recovery.markSucceeded(task.ID, s.now())
	}
	return outcome, nil
}

func (s *Service) recoverSubmit(task *RecoveryTask, app *Application) (SubmitResult, error) {
	var outcome SubmitResult

	runStep := func(step string, call func(*Application) error) bool {
		if err := call(app); err != nil {
			outcome.Task = s.recovery.enqueue(app.ID, "submit", task.BaseVersion, step, err, task.IdempotencyKey, s.now())
			return false
		}
		return true
	}

	switch task.FailedStep {
	case StepRegistryCheck:
		if !runStep(StepRegistryCheck, s.down.CheckRegistry) {
			return outcome, nil
		}
		if !runStep(StepRiskScoring, s.down.ScoreRisk) {
			return outcome, nil
		}
		if !runStep(StepCountersignRoute, s.down.RouteCountersigns) {
			return outcome, nil
		}
	case StepRiskScoring:
		if !runStep(StepRiskScoring, s.down.ScoreRisk) {
			return outcome, nil
		}
		if !runStep(StepCountersignRoute, s.down.RouteCountersigns) {
			return outcome, nil
		}
	case StepCountersignRoute:
		if !runStep(StepCountersignRoute, s.down.RouteCountersigns) {
			return outcome, nil
		}
	case StepSubmissionStore:
		// Retry begins directly at the atomic commit.
	}

	committed, err := s.repo.Commit(app.ID, task.BaseVersion, func(working *Application) error {
		if working.Status != StatusDraft {
			return fmt.Errorf("%w: only draft applications can be submitted", ErrState)
		}
		if err := s.down.PersistSubmission(working); err != nil {
			return err
		}
		working.Status = StatusSubmitted
		return nil
	}, s.now())
	if err != nil {
		if failed, ok := dependencyFailure(err); ok {
			outcome.Task = s.recovery.enqueue(app.ID, "submit", task.BaseVersion, StepSubmissionStore, failed, task.IdempotencyKey, s.now())
			return outcome, nil
		}
		return SubmitResult{}, err
	}
	outcome.App = committed
	return outcome, nil
}
