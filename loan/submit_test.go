package loan

import (
	"errors"
	"testing"
)

// failingDownstream fails a named step with a dependency error until it is
// repaired, letting tests drive the recovery lifecycle deterministically.
type failingDownstream struct {
	failStep string
	repaired bool
}

func (f *failingDownstream) CheckRegistry(app *Application) error {
	if !f.repaired && f.failStep == StepRegistryCheck {
		return DependencyFailure(errors.New("registry system unavailable"))
	}
	return nil
}

func (f *failingDownstream) ScoreRisk(app *Application) error {
	if !f.repaired && f.failStep == StepRiskScoring {
		return DependencyFailure(errors.New("risk engine timeout"))
	}
	return nil
}

func (f *failingDownstream) RouteCountersigns(app *Application) error {
	if !f.repaired && f.failStep == StepCountersignRoute {
		return DependencyFailure(errors.New("approver directory unreachable"))
	}
	return nil
}

func (f *failingDownstream) PersistSubmission(app *Application) error {
	if !f.repaired && f.failStep == StepSubmissionStore {
		return DependencyFailure(errors.New("submission ledger unavailable"))
	}
	return nil
}

// A failed dependency parks the operation in the recovery queue without
// advancing the version or fabricating a successful response.
func TestSubmit_FailureParksRecoveryTask(t *testing.T) {
	svc := testService()
	down := &failingDownstream{failStep: StepRegistryCheck}
	svc.WithDownstream(down)

	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})
	result, err := svc.Submit("app-1", app.Version, "submit-1")
	if err != nil {
		t.Fatalf("submit should park, not hard-fail: %v", err)
	}
	if !result.Blocked() || result.Task == nil {
		t.Fatal("expected a parked recovery task")
	}
	if result.Task.FailedStep != StepRegistryCheck || result.Task.FailureReason == "" {
		t.Fatalf("task must record the failed step and reason, got %+v", result.Task)
	}
	if result.App != nil {
		t.Fatal("blocked submit must not return a committed application")
	}

	current, _ := svc.GetApplication("app-1")
	if current.Version != app.Version || current.Status != StatusDraft {
		t.Fatalf("blocked submit must leave version and status untouched, got v%d %s",
			current.Version, current.Status)
	}

	tasks := svc.ListRecoveryTasks("app-1")
	if len(tasks) != 1 || tasks[0].ID != result.Task.ID {
		t.Fatalf("expected one pending task, got %+v", tasks)
	}

	// Retrying the same idempotent request returns the same task, never a duplicate.
	replay, err := svc.Submit("app-1", app.Version, "submit-1")
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if !replay.Blocked() || replay.Task.ID != result.Task.ID {
		t.Fatal("idempotent retry must replay the same recovery task")
	}
	if len(svc.ListRecoveryTasks("app-1")) != 1 {
		t.Fatal("idempotent retry must not enqueue another task")
	}
}

// Recovery resumes from the failed step and then commits atomically.
func TestRecoverTask_ResumesAndCommits(t *testing.T) {
	svc := testService()
	down := &failingDownstream{failStep: StepRiskScoring}
	svc.WithDownstream(down)

	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})
	result, _ := svc.Submit("app-1", app.Version, "submit-2")
	if !result.Blocked() {
		t.Fatal("expected parked task")
	}

	// While still broken, recovery re-parks at the same step.
	again, err := svc.RecoverTask(result.Task.ID)
	if err != nil {
		t.Fatalf("recover while broken: %v", err)
	}
	if !again.Blocked() || again.Task.FailedStep != StepRiskScoring {
		t.Fatalf("re-park expected at risk step, got %+v", again.Task)
	}

	// Repair the dependency and recover.
	down.repaired = true
	recovered, err := svc.RecoverTask(result.Task.ID)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if recovered.Blocked() || recovered.App == nil {
		t.Fatalf("expected successful recovery, got %+v", recovered)
	}
	if recovered.App.Status != StatusSubmitted || recovered.App.Version != 1 {
		t.Fatalf("recovered submit should commit once, got v%d %s",
			recovered.App.Version, recovered.App.Status)
	}

	// Original task is marked done; recovering again is rejected.
	if _, err := svc.RecoverTask(result.Task.ID); !errors.Is(err, ErrRecoveryDone) {
		t.Fatalf("recovering a finished task should fail, got %v", err)
	}
	if len(svc.ListRecoveryTasks("app-1")) != 0 {
		t.Fatal("succeeded task must leave the pending queue empty")
	}
}

// A failure at the final persistence step does not leave exhibits on
// different versions; the whole commit is rolled back and recoverable.
func TestSubmit_PersistenceFailureIsAtomic(t *testing.T) {
	svc := testService()
	down := &failingDownstream{failStep: StepSubmissionStore}
	svc.WithDownstream(down)

	app, _ := svc.CreateApplication("app-1", []Exhibit{
		painting("e1", TransportLand), ceramic("e2", TransportAir),
	})
	result, err := svc.Submit("app-1", app.Version, "submit-3")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if !result.Blocked() || result.Task.FailedStep != StepSubmissionStore {
		t.Fatalf("expected persistence parking, got %+v", result)
	}
	current, _ := svc.GetApplication("app-1")
	if current.Version != 0 || current.Status != StatusDraft || len(current.Exhibits) != 2 {
		t.Fatalf("atomicity violated: v%d %s exhibits=%d",
			current.Version, current.Status, len(current.Exhibits))
	}

	down.repaired = true
	recovered, err := svc.RecoverTask(result.Task.ID)
	if err != nil {
		t.Fatalf("recover: %v", err)
	}
	if recovered.App == nil || recovered.App.Status != StatusSubmitted {
		t.Fatalf("recovery should finish submission, got %+v", recovered)
	}
}

// Recovery against a stale version is rejected; newer edits win.
func TestRecoverTask_StaleVersionConflict(t *testing.T) {
	svc := testService()
	down := &failingDownstream{failStep: StepRegistryCheck}
	svc.WithDownstream(down)

	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})
	result, _ := svc.Submit("app-1", app.Version, "submit-4")

	// The target application changes while the task is queued.
	if _, err := svc.AddExhibit("app-1", app.Version, ceramic("e2", TransportSea)); err != nil {
		t.Fatalf("concurrent edit: %v", err)
	}
	down.repaired = true
	if _, err := svc.RecoverTask(result.Task.ID); !errors.Is(err, ErrConflict) {
		t.Fatalf("stale recovery must conflict, got %v", err)
	}
	current, _ := svc.GetApplication("app-1")
	if current.Status != StatusDraft {
		t.Fatal("stale recovery must not force an old submission onto newer state")
	}
}

// The happy path commits in one step and refuses a second submission.
func TestSubmit_HappyPathAndStateGuard(t *testing.T) {
	svc := testService()
	app, _ := svc.CreateApplication("app-1", []Exhibit{painting("e1", TransportLand)})
	result, err := svc.Submit("app-1", app.Version, "submit-ok")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	if result.Blocked() || result.App == nil || result.App.Status != StatusSubmitted {
		t.Fatalf("unexpected submit result: %+v", result)
	}
	if _, err := svc.Submit("app-1", result.App.Version, "submit-again"); !errors.Is(err, ErrState) {
		t.Fatalf("resubmitting a submitted app should fail, got %v", err)
	}
}
