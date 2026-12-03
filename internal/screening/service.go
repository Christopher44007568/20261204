package screening

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"time"
)

// Service is the transactional boundary for the screening workflow.
type Service struct {
	store    *Store
	registry *Registry
	engine   *Engine
	now      Clock
}

// NewService wires store, registry and engine together.
func NewService(store *Store, registry *Registry, now Clock) *Service {
	if now == nil {
		now = time.Now
	}
	return &Service{
		store:    store,
		registry: registry,
		engine:   NewEngine(registry, now),
		now:      now,
	}
}

// Engine exposes the engine for tests and replay wiring.
func (s *Service) Engine() *Engine { return s.engine }

// Registry exposes the rule registry.
func (s *Service) Registry() *Registry { return s.registry }

// Store exposes the persistence boundary.
func (s *Service) Store() *Store { return s.store }

// CreateApplication registers a new screening case.
func (s *Service) CreateApplication(id string, fields ApplicationFields) Application {
	if fields.Materials == nil {
		fields.Materials = map[string]Material{}
	}
	app := &Application{
		ID:           id,
		Fields:       fields,
		FieldVersion: map[string]int{},
		CreatedAt:    s.now().UTC(),
		UpdatedAt:    s.now().UTC(),
	}
	s.store.CreateApplication(app)
	s.engine.Invalidate(id)
	return *app
}

// PatchFields updates one or more fields and recomputes only dependent
// rules. Exceptions on unaffected rules remain valid and untouched.
func (s *Service) PatchFields(appID string, patch FieldPatch) (Application, Evaluation, error) {
	app, changed, err := s.store.UpdateFields(appID, patch)
	if err != nil {
		return Application{}, Evaluation{}, err
	}
	changedSet := map[string]bool{}
	for _, field := range changed {
		changedSet[field] = true
	}
	ev := s.evaluate(app, changedSet)
	return app, ev, nil
}

// UploadMaterial adds a material. Materials are independent of region, so
// later region switches leave every uploaded material in place.
func (s *Service) UploadMaterial(appID string, mat Material, blob []byte) (Application, Evaluation, error) {
	app, err := s.store.PutMaterial(appID, mat, blob)
	if err != nil {
		return Application{}, Evaluation{}, err
	}
	ev := s.evaluate(app, map[string]bool{FieldMaterials: true})
	return app, ev, nil
}

// GrantException records a manual exception with mandatory approval source
// and validity window.
func (s *Service) GrantException(appID string, exc ManualException) (ManualException, error) {
	if exc.ApprovalSource == "" {
		return ManualException{}, fmt.Errorf("%w: approval_source is required", ErrInvalidInput)
	}
	if exc.ExpiresAt.IsZero() {
		return ManualException{}, fmt.Errorf("%w: expires_at is required", ErrInvalidInput)
	}
	if !exc.ExpiresAt.After(s.now()) {
		return ManualException{}, fmt.Errorf("%w: expires_at must be in the future", ErrInvalidInput)
	}
	if exc.GrantedAt.IsZero() {
		exc.GrantedAt = s.now().UTC()
	}
	if _, ok := s.registry.RuleVersion(exc.RuleID); !ok {
		return ManualException{}, fmt.Errorf("%w: unknown rule %s", ErrInvalidInput, exc.RuleID)
	}
	if exc.Status == "" {
		exc.Status = ExceptionActive
	}
	s.store.AddException(appID, exc)
	return exc, nil
}

// RevokeException disables an exception.
func (s *Service) RevokeException(appID, exceptionID string) error {
	for _, exc := range s.store.ListExceptions(appID) {
		if exc.ID != exceptionID {
			continue
		}
		now := s.now().UTC()
		exc.Status = ExceptionRevoked
		exc.RevokedAt = &now
		return s.store.ReplaceException(appID, exc)
	}
	return ErrNotFound
}

// UpdateRules installs new rules and re-verifies every existing exception:
// exceptions whose rule changed move to needs_rereview instead of silently
// keeping their override power.
func (s *Service) UpdateRules(next []Rule) int {
	s.registry.ReplaceRules(next)
	flagged := 0
	for _, app := range s.store.ListApplications() {
		for _, exc := range s.store.ListExceptions(app.ID) {
			current, ok := s.registry.RuleVersion(exc.RuleID)
			if exc.Status == ExceptionActive && (!ok || current != exc.RuleVersion) {
				exc.Status = ExceptionNeedsReview
				if ok {
					exc.RecheckNote = fmt.Sprintf("规则 %s 已更新至版本 %d，旧例外需重新核验", exc.RuleID, current)
				} else {
					exc.RecheckNote = fmt.Sprintf("规则 %s 已被移除，旧例外需重新核验", exc.RuleID)
				}
				_ = s.store.ReplaceException(app.ID, exc)
				flagged++
			}
		}
		s.engine.Invalidate(app.ID)
	}
	return flagged
}

// ReapproveException re-bases an exception onto the current rule version
// after a reviewer re-verifies it.
func (s *Service) ReapproveException(appID, exceptionID, approver, note string, expiresAt time.Time) (ManualException, error) {
	for _, exc := range s.store.ListExceptions(appID) {
		if exc.ID != exceptionID {
			continue
		}
		current, ok := s.registry.RuleVersion(exc.RuleID)
		if !ok {
			return ManualException{}, fmt.Errorf("%w: rule no longer exists", ErrInvalidInput)
		}
		exc.RuleVersion = current
		exc.Approver = approver
		exc.RecheckNote = note
		exc.ExpiresAt = expiresAt.UTC()
		exc.Status = ExceptionActive
		exc.RevokedAt = nil
		if err := s.store.ReplaceException(appID, exc); err != nil {
			return ManualException{}, err
		}
		return exc, nil
	}
	return ManualException{}, ErrNotFound
}

// RunScreening creates a new run of the given action. Earlier runs of the
// same action become superseded read-only records; already confirmed runs
// are never rewritten.
func (s *Service) RunScreening(appID, action, requestID string) (ScreeningRun, error) {
	app, err := s.store.GetApplication(appID)
	if err != nil {
		return ScreeningRun{}, err
	}
	ev := s.evaluate(app, nil)
	run := ScreeningRun{
		ID:              fmt.Sprintf("run-%d", time.Now().UnixNano()),
		ApplicationID:   appID,
		Action:          action,
		Status:          RunDraft,
		CreatedAt:       s.now().UTC(),
		ContentHash:     hashEvaluation(ev),
		Evaluation:      ev,
		SourceRequestID: requestID,
	}
	s.store.AddRun(&run)
	s.store.MarkSuperseded(appID, action, run.ID)
	return run, nil
}

// ConfirmScreening locks a run. A later run cannot overwrite a confirmed
// conclusion; confirming a superseded run is rejected.
func (s *Service) ConfirmScreening(runID string) (ScreeningRun, error) {
	return s.store.ConfirmRun(runID)
}

// ReEvaluate returns a fresh evaluation using the cache without creating a run.
func (s *Service) ReEvaluate(appID string, changedFields map[string]bool) (Evaluation, error) {
	app, err := s.store.GetApplication(appID)
	if err != nil {
		return Evaluation{}, err
	}
	return s.evaluate(app, changedFields), nil
}

func (s *Service) evaluate(app Application, changed map[string]bool) Evaluation {
	return s.engine.Evaluate(EvaluateRequest{
		ApplicationID: app.ID,
		Fields:        app.Fields,
		Exceptions:    s.store.ListExceptions(app.ID),
		ChangedFields: changed,
	})
}

func hashEvaluation(ev Evaluation) string {
	payload, _ := json.Marshal(struct {
		Version  int          `json:"v"`
		Results  []RuleResult `json:"results"`
		Eligible bool         `json:"eligible"`
	}{ev.RuleSetVersion, ev.Results, ev.Eligible})
	sum := sha256.Sum256(payload)
	return hex.EncodeToString(sum[:])
}
