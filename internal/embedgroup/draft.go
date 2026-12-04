package embedgroup

// CreateDraft stores a draft explicitly attributed to ownerID so the work is
// clearly owned while it waits to be continued.
func (s *Service) CreateDraft(ownerID, label, payload string) *Draft {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.clock()
	draft := &Draft{
		ID:        s.nextID("draft"),
		OwnerID:   ownerID,
		Label:     label,
		Payload:   payload,
		Continued: false,
		UpdatedAt: now,
		CreatedAt: now,
	}
	s.drafts[draft.ID] = draft
	s.draftOrder = append(s.draftOrder, draft.ID)
	s.bumpVersion()
	return draft
}

// ContinueDraft resumes a draft. Only the owning identity may continue it; any
// other caller is rejected without modifying the draft.
func (s *Service) ContinueDraft(draftID, actorID, appendedPayload string) (*Draft, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	draft, ok := s.drafts[draftID]
	if !ok {
		return nil, ErrDraftNotFound
	}
	if draft.OwnerID != actorID {
		return nil, ErrNotDraftOwner
	}
	if appendedPayload != "" {
		if draft.Payload != "" {
			draft.Payload += "\n"
		}
		draft.Payload += appendedPayload
	}
	draft.Continued = true
	draft.UpdatedAt = s.clock()
	s.bumpVersion()
	return draft, nil
}

// GetDraft returns a draft by ID.
func (s *Service) GetDraft(draftID string) (*Draft, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	draft, ok := s.drafts[draftID]
	if !ok {
		return nil, ErrDraftNotFound
	}
	return draft, nil
}

// Drafts returns all drafts in creation order.
func (s *Service) Drafts() []*Draft {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]*Draft, 0, len(s.draftOrder))
	for _, id := range s.draftOrder {
		out = append(out, s.drafts[id])
	}
	return out
}
