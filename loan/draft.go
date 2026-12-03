package loan

import "fmt"

// Draft is a staged, not-yet-committed edit of one application. The
// stored application stays untouched until CommitDraft; CancelDraft
// discards the stage and restores the original request.
type Draft struct {
	ApplicationID string
	BaseVersion   int
	Exhibits      []Exhibit
	Changes       []DraftChange
	Committed     bool
}

// DraftChange describes one staged transport-mode addition for audit.
type DraftChange struct {
	ExhibitID   string
	AddedMode   TransportMode
	ReasonCode  string
	Description string
}

// StageTransportAddition stages a new transport mode for one exhibit.
// Only the requirements implied by the new mode are added on commit;
// existing requirements are never removed by this operation.
func (s *Service) StageTransportAddition(id string, baseVersion int, exhibitID string, mode TransportMode) (*Draft, error) {
	if exhibitID == "" {
		return nil, fmt.Errorf("%w: exhibit id is required", ErrValidation)
	}
	if !s.rules.knownTransport(mode) {
		return nil, fmt.Errorf("%w: unknown transport mode %q", ErrValidation, mode)
	}
	app, err := s.repo.Get(id)
	if err != nil {
		return nil, err
	}
	if app.Version != baseVersion {
		return nil, fmt.Errorf("%w: requested base version %d, current version %d", ErrConflict, baseVersion, app.Version)
	}
	if app.Status != StatusDraft {
		return nil, fmt.Errorf("%w: transport changes require a draft application", ErrState)
	}

	s.mu.Lock()
	defer s.mu.Unlock()

	draft := s.drafts[id]
	if draft == nil || draft.BaseVersion != app.Version {
		draft = &Draft{ApplicationID: id, BaseVersion: app.Version, Exhibits: cloneExhibits(app.Exhibits)}
		s.drafts[id] = draft
	}

	target := -1
	for i := range draft.Exhibits {
		if draft.Exhibits[i].ID == exhibitID {
			target = i
			break
		}
	}
	if target < 0 {
		return nil, fmt.Errorf("%w: exhibit %q not in application", ErrNotFound, exhibitID)
	}
	for _, existing := range draft.Exhibits[target].Transports {
		if existing == mode {
			return nil, fmt.Errorf("%w: transport mode %q already staged or present for exhibit %q", ErrValidation, mode, exhibitID)
		}
	}

	rule := s.rules.transportMaterials[mode]
	draft.Exhibits[target].Transports = append(draft.Exhibits[target].Transports, mode)
	draft.Changes = append(draft.Changes, DraftChange{
		ExhibitID: exhibitID, AddedMode: mode,
		ReasonCode: rule.ReasonCode, Description: rule.Description,
	})
	return cloneDraft(draft), nil
}

// CancelDraft abandons the staged transport additions. The committed
// application is never modified, so the original request is restored.
func (s *Service) CancelDraft(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft, ok := s.drafts[id]
	if !ok {
		return ErrNoDraft
	}
	if draft.Committed {
		// The edit already became a version; cancelling now only removes
		// the retained idempotency anchor without touching the application.
		delete(s.drafts, id)
		return nil
	}
	delete(s.drafts, id)
	return nil
}

// GetDraft returns the staged edit for inspection.
func (s *Service) GetDraft(id string) (*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	draft, ok := s.drafts[id]
	if !ok {
		return nil, ErrNoDraft
	}
	return cloneDraft(draft), nil
}

// CommitDraft applies the staged exhibits and recomputes every
// requirement in a single versioned commit.
func (s *Service) CommitDraft(id string, idempotencyKey string) (*Application, error) {
	s.mu.Lock()
	draft, ok := s.drafts[id]
	s.mu.Unlock()
	if !ok {
		return nil, ErrNoDraft
	}
	baseVersion := draft.BaseVersion
	staged := cloneDraft(draft)

	result, _, err := s.idempotent(id, idempotencyKey, "commit_draft", func() (*Application, *RecoveryTask, error) {
		committed, commitErr := s.repo.Commit(id, baseVersion, func(app *Application) error {
			if app.Status != StatusDraft {
				return fmt.Errorf("%w: transport changes require a draft application", ErrState)
			}
			app.Exhibits = cloneExhibits(staged.Exhibits)
			app.Materials, app.Countersigns = s.rules.recompute(app.Exhibits)
			return nil
		}, s.now())
		if commitErr != nil {
			return nil, nil, commitErr
		}
		return committed, nil, nil
	})
	if err != nil {
		return nil, err
	}

	s.mu.Lock()
	if current, ok := s.drafts[id]; ok && current.BaseVersion == baseVersion {
		// Keep the committed draft around as the idempotency anchor until a
		// newer staged edit replaces it; cancel on a committed draft is a no-op.
		current.Committed = true
	}
	s.mu.Unlock()
	return result, nil
}

func cloneDraft(d *Draft) *Draft {
	return &Draft{
		ApplicationID: d.ApplicationID,
		BaseVersion:   d.BaseVersion,
		Exhibits:      cloneExhibits(d.Exhibits),
		Changes:       append([]DraftChange(nil), d.Changes...),
		Committed:     d.Committed,
	}
}
