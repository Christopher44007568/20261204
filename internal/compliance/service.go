package compliance

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
)

type Clock func() time.Time

type Service struct {
	mu            sync.RWMutex
	now           Clock
	people        map[string]Person
	versions      map[string]*TrainingVersion
	activeCourse  map[string]string
	confirmations map[string]*Confirmation
	evidence      map[string]*Evidence
	results       []*ResultSource
	audit         []*AuditEvent
	reminders     map[string]*Reminder
	seedAt        time.Time
}

type Options struct {
	Clock Clock
}

func NewService(opts Options) *Service {
	clock := opts.Clock
	if clock == nil {
		clock = func() time.Time { return time.Now().UTC().Truncate(time.Second) }
	}
	seedAt := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	s := &Service{
		now:           clock,
		people:        make(map[string]Person),
		versions:      make(map[string]*TrainingVersion),
		activeCourse:  make(map[string]string),
		confirmations: make(map[string]*Confirmation),
		evidence:      make(map[string]*Evidence),
		reminders:     make(map[string]*Reminder),
		seedAt:        seedAt,
	}
	s.seed()
	return s
}

func (s *Service) seed() {
	s.people = map[string]Person{
		"person-1001": {ID: "person-1001", Name: "Alice Chen", Role: RoleEmployee},
		"person-1002": {ID: "person-1002", Name: "Bob Li", Role: RoleManager},
		"person-1003": {ID: "person-1003", Name: "Carol Wu", Role: RoleFinance},
	}
	versionSeed := []TrainingVersion{
		{CourseID: "course-security", Title: "Security Fundamentals", Version: 1, ApplicableRoles: []Role{RoleEmployee, RoleManager, RoleFinance}, DueAfterDays: 30, ExpiresAfterDays: 365},
		{CourseID: "course-privacy", Title: "Data Privacy Essentials", Version: 1, ApplicableRoles: []Role{RoleEmployee, RoleManager}, DueAfterDays: 45, ExpiresAfterDays: 365},
		{CourseID: "course-manager-duty", Title: "Manager Compliance Duties", Version: 1, ApplicableRoles: []Role{RoleManager}, DueAfterDays: 30, ExpiresAfterDays: 365},
		{CourseID: "course-anti-bribery", Title: "Anti-Bribery Controls", Version: 1, ApplicableRoles: []Role{RoleFinance}, DueAfterDays: 30, ExpiresAfterDays: 365},
	}
	for i := range versionSeed {
		v := versionSeed[i]
		v.ID = StableID("trn", v.CourseID, fmt.Sprintf("%d", v.Version))
		v.PublishedAt = s.seedAt
		v.Active = true
		_copy := v
		s.versions[v.ID] = &_copy
		s.activeCourse[v.CourseID] = v.ID
		s.createConfirmationsLocked(&_copy, s.seedAt)
	}
}

func (s *Service) createConfirmationsLocked(v *TrainingVersion, at time.Time) {
	ids := make([]string, 0, len(s.people))
	for id := range s.people {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		p := s.people[id]
		if !roleIn(v.ApplicableRoles, p.Role) {
			continue
		}
		c := &Confirmation{
			ID:                StableID("cnf", p.ID, v.CourseID, v.ID),
			PersonID:          p.ID,
			PersonNameAtIssue: p.Name,
			RoleAtIssue:       p.Role,
			CourseID:          v.CourseID,
			TrainingVersionID: v.ID,
			TrainingVersion:   v.Version,
			Title:             v.Title,
			ApplicableRole:    p.Role,
			Status:            StatusPending,
			CreatedAt:         at,
			DueAt:             at.AddDate(0, 0, v.DueAfterDays),
			ResultState:       "none",
		}
		s.confirmations[c.ID] = c
	}
}

func roleIn(roles []Role, role Role) bool {
	for _, r := range roles {
		if r == role {
			return true
		}
	}
	return false
}

func (s *Service) nowUTC() time.Time {
	return s.now().UTC().Truncate(time.Second)
}

func cloneRoles(roles []Role) []Role {
	out := make([]Role, len(roles))
	copy(out, roles)
	return out
}

func (s *Service) ListPeople() []Person {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Person, 0, len(s.people))
	for _, p := range s.people {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) ListVersions(activeOnly bool) []TrainingVersion {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]TrainingVersion, 0, len(s.versions))
	for _, v := range s.versions {
		if activeOnly && !v.Active {
			continue
		}
		cp := *v
		cp.ApplicableRoles = cloneRoles(v.ApplicableRoles)
		out = append(out, cp)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].CourseID == out[j].CourseID {
			return out[i].Version > out[j].Version
		}
		return out[i].CourseID < out[j].CourseID
	})
	return out
}

func (s *Service) Person(id string) (Person, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.people[id]
	return p, ok
}

func (s *Service) Confirmation(id string) (*Confirmation, []ResultSource, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	c, ok := s.confirmations[id]
	if !ok {
		return nil, nil, NewError("not_found", "confirmation not found", "no confirmation exists with id "+id)
	}
	cp := *c
	cp.Status = s.effectiveStatusLocked(c)
	sources := s.resultsForLocked(id)
	return &cp, sources, nil
}

func (s *Service) resultsForLocked(confirmationID string) []ResultSource {
	out := make([]ResultSource, 0)
	for _, r := range s.results {
		if r.ConfirmationID == confirmationID {
			cp := *r
			out = append(out, cp)
		}
	}
	return out
}

func (s *Service) effectiveStatusLocked(c *Confirmation) ConfirmationStatus {
	if c.CancelledAt != nil {
		return StatusCancelled
	}
	if c.Status == StatusCompleted {
		if c.EvidenceID == "" {
			return StatusEvidenceMissing
		}
		ev, ok := s.evidence[c.EvidenceID]
		if !ok || !ev.Verified {
			return StatusEvidenceMissing
		}
		if ev.PersonID != c.PersonID || ev.CourseID != c.CourseID || ev.TrainingVersion != c.TrainingVersionID {
			return StatusEvidenceMissing
		}
	}
	if c.Contested && c.Status != StatusCancelled && c.Status != StatusExpired {
		return StatusContested
	}
	return c.Status
}

func (s *Service) Checklist(personID string) (*Checklist, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	person, ok := s.people[personID]
	if !ok {
		return nil, NewError("person_not_found", "person not found", "no person exists with id "+personID)
	}
	out := &Checklist{
		PersonID:   person.ID,
		PersonName: person.Name,
		Role:       person.Role,
		Items:      make([]ChecklistItem, 0),
	}
	ids := make([]string, 0)
	for id, c := range s.confirmations {
		if c.PersonID != person.ID || c.RoleAtIssue != person.Role {
			continue
		}
		activeID := s.activeCourse[c.CourseID]
		if activeID != c.TrainingVersionID {
			continue
		}
		if v := s.versions[activeID]; v != nil && v.PublishedAt.After(out.GeneratedAt) {
			out.GeneratedAt = v.PublishedAt
		}
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		c := s.confirmations[id]
		out.Items = append(out.Items, s.checklistItemLocked(c))
	}
	return out, nil
}

func (s *Service) checklistItemLocked(c *Confirmation) ChecklistItem {
	return ChecklistItem{
		ConfirmationID:    c.ID,
		CourseID:          c.CourseID,
		Title:             c.Title,
		TrainingVersionID: c.TrainingVersionID,
		TrainingVersion:   c.TrainingVersion,
		ApplicableRole:    c.ApplicableRole,
		Status:            s.effectiveStatusLocked(c),
		EvidenceID:        c.EvidenceID,
		DueAt:             c.DueAt,
		ExpiresAt:         c.ExpiresAt,
		ExpiredAt:         c.ExpiredAt,
		CompletedAt:       c.CompletedAt,
		CompletedByID:     c.CompletedByID,
		CompletedByName:   c.CompletedByName,
	}
}

func (s *Service) History(personID, versionID string) ([]HistoricalChecklist, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	person, ok := s.people[personID]
	if !ok {
		return nil, NewError("person_not_found", "person not found", "no person exists with id "+personID)
	}
	byVersion := make(map[string][]*Confirmation)
	for _, c := range s.confirmations {
		if c.PersonID != person.ID {
			continue
		}
		if versionID != "" && c.TrainingVersionID != versionID {
			continue
		}
		byVersion[c.TrainingVersionID] = append(byVersion[c.TrainingVersionID], c)
	}
	versionIDs := make([]string, 0, len(byVersion))
	for id := range byVersion {
		versionIDs = append(versionIDs, id)
	}
	sort.Strings(versionIDs)
	out := make([]HistoricalChecklist, 0, len(versionIDs))
	for _, vID := range versionIDs {
		v, ok := s.versions[vID]
		if !ok {
			continue
		}
		h := HistoricalChecklist{
			PersonID:          person.ID,
			TrainingVersionID: vID,
			TrainingVersion:   v.Version,
			CapturedAt:        s.nowUTC(),
			CompletedBy:       make([]string, 0),
		}
		sort.Slice(byVersion[vID], func(i, j int) bool {
			return byVersion[vID][i].CourseID < byVersion[vID][j].CourseID
		})
		for _, c := range byVersion[vID] {
			item := s.checklistItemLocked(c)
			if c.CompletedAt != nil && c.CompletedByName != "" {
				h.CompletedBy = append(h.CompletedBy, c.CompletedByName)
			}
			h.Items = append(h.Items, item)
		}
		out = append(out, h)
	}
	return out, nil
}

func (s *Service) PublishVersion(req PublishVersionRequest) (*PublishResult, error) {
	req.CourseID = strings.TrimSpace(req.CourseID)
	req.Title = strings.TrimSpace(req.Title)
	if req.CourseID == "" || req.Title == "" {
		return nil, NewError("validation_error", "invalid training version", "course_id and title are required")
	}
	if req.Version < 1 {
		return nil, NewError("validation_error", "invalid training version", "version must be at least 1")
	}
	if len(req.ApplicableRoles) == 0 {
		return nil, NewError("validation_error", "invalid training version", "at least one applicable role is required")
	}
	for _, role := range req.ApplicableRoles {
		if !validRole(role) {
			return nil, NewError("validation_error", "invalid training version", "unsupported applicable role "+string(role))
		}
	}
	if req.DueAfterDays < 1 || req.ExpiresAfterDays < 1 {
		return nil, NewError("validation_error", "invalid training version", "due_after_days and expires_after_days must be positive")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowUTC()
	vID := StableID("trn", req.CourseID, fmt.Sprintf("%d", req.Version))
	if _, exists := s.versions[vID]; exists {
		return nil, NewError("version_conflict", "training version already exists", "publish a new version number instead of reusing "+req.CourseID+" v"+fmt.Sprintf("%d", req.Version))
	}
	if activeID := s.activeCourse[req.CourseID]; activeID != "" {
		old := s.versions[activeID]
		if req.Version <= old.Version {
			return nil, NewError("version_conflict", "training version is older than the active version", fmt.Sprintf("active version is %d; new version must be greater", old.Version))
		}
		old.Active = false
	}

	v := TrainingVersion{
		ID:               vID,
		CourseID:         req.CourseID,
		Title:            req.Title,
		Version:          req.Version,
		ApplicableRoles:  cloneRoles(req.ApplicableRoles),
		DueAfterDays:     req.DueAfterDays,
		ExpiresAfterDays: req.ExpiresAfterDays,
		PublishedAt:      now,
		Active:           true,
	}
	s.versions[vID] = &v
	s.activeCourse[v.CourseID] = vID

	expiredIDs := make([]string, 0)
	for id, c := range s.confirmations {
		if c.CourseID != v.CourseID || c.TrainingVersionID == vID {
			continue
		}
		switch c.Status {
		case StatusPending, StatusCompleted, StatusContested, StatusEvidenceMissing:
			c.Status = StatusExpired
			expiredAt := now
			c.ExpiredAt = &expiredAt
			expiredIDs = append(expiredIDs, id)
		}
	}
	sort.Strings(expiredIDs)
	for id := range s.reminders {
		r := s.reminders[id]
		for _, expiredID := range expiredIDs {
			if r.ConfirmationID == expiredID && r.Status == "pending" {
				r.Status = "cancelled"
			}
		}
	}
	before := len(s.confirmations)
	s.createConfirmationsLocked(&v, now)
	newCount := len(s.confirmations) - before
	s.audit = append(s.audit, &AuditEvent{
		ID:         StableID("aud", "publish", vID, now.Format(time.RFC3339)),
		Type:       "training_version_published",
		Reason:     "active training version replaced",
		OccurredAt: now,
		Details: map[string]any{
			"version_id":       vID,
			"course_id":        v.CourseID,
			"expired_ids":      expiredIDs,
			"new_items":        newCount,
			"applicable_roles": v.ApplicableRoles,
		},
	})
	cp := v
	cp.ApplicableRoles = cloneRoles(v.ApplicableRoles)
	return &PublishResult{
		Version:           cp,
		ExpiredCount:      len(expiredIDs),
		NewChecklistItems: newCount,
		ExpiredIDs:        expiredIDs,
	}, nil
}

func validRole(role Role) bool {
	return role == RoleEmployee || role == RoleManager || role == RoleFinance
}

func (s *Service) AddEvidence(req EvidenceRequest) (*EvidenceResult, error) {
	req.PersonID = strings.TrimSpace(req.PersonID)
	req.Kind = strings.TrimSpace(req.Kind)
	req.Reference = strings.TrimSpace(req.Reference)
	if req.PersonID == "" || req.CourseID == "" || req.Kind == "" || req.Reference == "" {
		return nil, NewError("evidence_required", "completion evidence is incomplete", "person_id, course_id, kind and reference are required")
	}

	s.mu.Lock()
	defer s.mu.Unlock()
	person, ok := s.people[req.PersonID]
	if !ok {
		return nil, NewError("person_not_found", "person not found", "no person exists with id "+req.PersonID)
	}
	versionID := req.TrainingVersionID
	if versionID == "" {
		if req.Version > 0 {
			versionID = StableID("trn", req.CourseID, fmt.Sprintf("%d", req.Version))
		} else {
			versionID = s.activeCourse[req.CourseID]
		}
	}
	v, ok := s.versions[versionID]
	if !ok {
		return nil, NewError("training_version_not_found", "training version not found", "no version exists for course "+req.CourseID+" and supplied version")
	}
	if v.CourseID != req.CourseID {
		return nil, NewError("evidence_mismatch", "completion evidence does not match course", "evidence course must match the training version course")
	}
	if !v.Active {
		return nil, NewError("training_version_expired", "cannot attach evidence to an inactive training version", "old confirmations are expired; retraining must use the active version")
	}
	if !roleIn(v.ApplicableRoles, person.Role) {
		return nil, NewError("role_not_applicable", "training version does not apply to this role", "person role "+string(person.Role)+" is not in the applicable roles for this training version")
	}
	signature := StableID("evd", person.ID, v.CourseID, v.ID, req.Kind, req.Reference)
	if existing, found := s.evidence[signature]; found {
		cp := *existing
		return &EvidenceResult{Evidence: cp, Created: false}, nil
	}
	at := s.nowUTC()
	if req.ProvidedAt != nil {
		at = req.ProvidedAt.UTC().Truncate(time.Second)
	}
	verified := true
	if req.Verified != nil {
		verified = *req.Verified
	}
	ev := &Evidence{
		ID:              signature,
		PersonID:        person.ID,
		CourseID:        v.CourseID,
		TrainingVersion: v.ID,
		Kind:            req.Kind,
		Reference:       req.Reference,
		MockDigest:      MockDigest(person.ID, v.CourseID, v.ID, req.Kind, req.Reference),
		Verified:        verified,
		ProvidedAt:      at,
	}
	s.evidence[ev.ID] = ev
	s.audit = append(s.audit, &AuditEvent{
		ID:         StableID("aud", "evidence", ev.ID, at.Format(time.RFC3339)),
		Type:       "evidence_recorded",
		PersonID:   person.ID,
		OccurredAt: at,
		Details: map[string]any{
			"evidence_id": ev.ID,
			"course_id":   ev.CourseID,
			"version_id":  ev.TrainingVersion,
			"verified":    verified,
		},
	})
	cp := *ev
	return &EvidenceResult{Evidence: cp, Created: true}, nil
}

func (s *Service) Evidence(id string) (*Evidence, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	ev, ok := s.evidence[id]
	if !ok {
		return nil, NewError("evidence_not_found", "completion evidence not found", "no evidence exists with id "+id)
	}
	cp := *ev
	return &cp, nil
}

func (s *Service) ListEvidence(personID string) []Evidence {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Evidence, 0)
	for _, ev := range s.evidence {
		if personID != "" && ev.PersonID != personID {
			continue
		}
		out = append(out, *ev)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

func (s *Service) DeleteEvidence(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	ev, ok := s.evidence[id]
	if !ok {
		return NewError("evidence_not_found", "completion evidence not found", "no evidence exists with id "+id)
	}
	delete(s.evidence, id)
	now := s.nowUTC()
	s.audit = append(s.audit, &AuditEvent{
		ID:         StableID("aud", "evidence_deleted", id, now.Format(time.RFC3339)),
		Type:       "evidence_deleted",
		PersonID:   ev.PersonID,
		Reason:     "completion evidence is no longer available; completed status must not be displayed",
		OccurredAt: now,
		Details:    map[string]any{"evidence_id": id, "confirmation_ids": s.confirmationIDsForEvidenceLocked(id)},
	})
	return nil
}

func (s *Service) confirmationIDsForEvidenceLocked(evidenceID string) []string {
	out := make([]string, 0)
	for id, c := range s.confirmations {
		if c.EvidenceID == evidenceID {
			out = append(out, id)
		}
	}
	sort.Strings(out)
	return out
}

func (s *Service) Complete(id string, req CompleteRequest) (*Confirmation, []ResultSource, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.confirmations[id]
	if !ok {
		return nil, nil, NewError("not_found", "confirmation not found", "no confirmation exists with id "+id)
	}
	now := s.nowUTC()
	if err := s.validateCompletionLocked(c, req, now); err != nil {
		return nil, nil, err
	}
	s.applyCompletionLocked(c, req, now)
	cp := *c
	return &cp, s.resultsForLocked(id), nil
}

func (s *Service) validateCompletionLocked(c *Confirmation, req CompleteRequest, now time.Time) error {
	if c.CancelledAt != nil {
		return NewError("task_cancelled", "cancelled confirmation cannot be completed", "the user cancelled this task; only audit events may be recorded")
	}
	if c.Status == StatusExpired {
		return NewError("confirmation_expired", "expired confirmation cannot be completed", "training version changed before this confirmation was completed; use the active version")
	}
	if c.Status == StatusCompleted {
		return NewError("already_completed", "confirmation is already completed", "completed confirmations are immutable")
	}
	if req.EvidenceID == "" {
		return NewError("evidence_required", "completion evidence is required", "role membership and batch operations cannot substitute for per-person evidence")
	}
	ev, ok := s.evidence[req.EvidenceID]
	if !ok {
		return NewError("evidence_required", "completion evidence is missing", "evidence id "+req.EvidenceID+" does not exist; provide verified evidence first")
	}
	if !ev.Verified {
		return NewError("evidence_invalid", "completion evidence is not verified", "evidence "+ev.ID+" is not verified")
	}
	if ev.PersonID != c.PersonID || ev.CourseID != c.CourseID || ev.TrainingVersion != c.TrainingVersionID {
		return NewError("evidence_mismatch", "completion evidence does not match the confirmation", "evidence must belong to the same person, course and training version")
	}
	if req.CompletedByID != "" {
		if _, ok := s.people[req.CompletedByID]; !ok {
			return NewError("completer_not_found", "completer not found", "no person exists with id "+req.CompletedByID)
		}
	}
	_ = now
	return nil
}

func (s *Service) applyCompletionLocked(c *Confirmation, req CompleteRequest, now time.Time) {
	ev := s.evidence[req.EvidenceID]
	completer := s.people[c.PersonID]
	if req.CompletedByID != "" {
		completer = s.people[req.CompletedByID]
	}
	c.EvidenceID = ev.ID
	c.Status = StatusCompleted
	c.CompletedAt = &now
	c.CompletedByID = completer.ID
	c.CompletedByName = completer.Name
	if v, ok := s.versions[c.TrainingVersionID]; ok {
		expires := now.AddDate(0, 0, v.ExpiresAfterDays)
		c.ExpiresAt = &expires
	}
	s.cancelPendingRemindersLocked(c.ID)
	s.audit = append(s.audit, &AuditEvent{
		ID:             StableID("aud", "complete", c.ID, now.Format(time.RFC3339)),
		Type:           "confirmation_completed",
		ConfirmationID: c.ID,
		PersonID:       c.PersonID,
		OccurredAt:     now,
		Details: map[string]any{
			"course_id":       c.CourseID,
			"version_id":      c.TrainingVersionID,
			"evidence_id":     ev.ID,
			"completed_by_id": completer.ID,
		},
	})
}

func (s *Service) BatchComplete(req BatchCompleteRequest) (*BatchCompleteResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	targets := make([]*Confirmation, 0)
	if len(req.PersonIDs) > 0 {
		ids := make([]string, 0, len(s.confirmations))
		for id, c := range s.confirmations {
			if c.Status == StatusPending || c.Status == StatusEvidenceMissing {
				for _, personID := range req.PersonIDs {
					if c.PersonID == personID {
						ids = append(ids, id)
					}
				}
			}
		}
		sort.Strings(ids)
		for _, id := range ids {
			targets = append(targets, s.confirmations[id])
		}
	} else if req.Role != "" {
		for _, c := range s.confirmations {
			if c.ApplicableRole == req.Role && (c.Status == StatusPending || c.Status == StatusEvidenceMissing) {
				targets = append(targets, c)
			}
		}
		sort.Slice(targets, func(i, j int) bool { return targets[i].ID < targets[j].ID })
	} else {
		return nil, NewError("validation_error", "batch target is missing", "provide person_ids or role")
	}
	if len(targets) == 0 {
		return nil, NewError("nothing_to_complete", "no pending confirmations found", "batch target has no pending checklist items")
	}
	if len(req.EvidenceIDs) == 0 {
		return nil, NewError("batch_evidence_required", "batch completion cannot supply missing evidence", "role membership and batch target selection do not create evidence; provide verified evidence_ids for every confirmation")
	}
	now := s.nowUTC()
	for i, c := range targets {
		evidenceID, ok := req.EvidenceIDs[c.ID]
		if !ok || evidenceID == "" {
			return nil, NewError("batch_evidence_required", "batch completion cannot supply missing evidence", "no evidence_id supplied for confirmation "+c.ID+"; no items were changed")
		}
		reqOne := CompleteRequest{EvidenceID: evidenceID}
		if err := s.validateCompletionLocked(c, reqOne, now); err != nil {
			if domainErr, ok := err.(*DomainError); ok {
				domainErr.Reason += "; no batch items were changed"
				return nil, domainErr
			}
			return nil, err
		}
		_ = i
	}
	out := &BatchCompleteResult{}
	for _, c := range targets {
		s.applyCompletionLocked(c, CompleteRequest{EvidenceID: req.EvidenceIDs[c.ID]}, now)
		out.CompletedIDs = append(out.CompletedIDs, c.ID)
	}
	out.CompletedCount = len(out.CompletedIDs)
	return out, nil
}

func (s *Service) Cancel(id string) (*Confirmation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.confirmations[id]
	if !ok {
		return nil, NewError("not_found", "confirmation not found", "no confirmation exists with id "+id)
	}
	now := s.nowUTC()
	if c.CancelledAt != nil {
		cp := *c
		return &cp, nil
	}
	if c.Status == StatusCompleted {
		return nil, NewError("already_completed", "completed confirmation cannot be cancelled", "completed confirmations are immutable")
	}
	if c.Status == StatusExpired {
		return nil, NewError("confirmation_expired", "expired confirmation cannot be cancelled", "the training version changed and the old confirmation is already expired")
	}
	c.CancelledAt = &now
	c.Status = StatusCancelled
	for _, r := range s.reminders {
		if r.ConfirmationID == id && r.Status == "pending" {
			r.Status = "cancelled"
		}
	}
	s.audit = append(s.audit, &AuditEvent{
		ID:             StableID("aud", "cancel", id, now.Format(time.RFC3339)),
		Type:           "confirmation_cancelled",
		ConfirmationID: id,
		PersonID:       c.PersonID,
		Reason:         "user cancelled the confirmation task",
		OccurredAt:     now,
	})
	cp := *c
	return &cp, nil
}

func (s *Service) Unload(id string) (*Confirmation, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.confirmations[id]
	if !ok {
		return nil, NewError("not_found", "confirmation not found", "no confirmation exists with id "+id)
	}
	now := s.nowUTC()
	if c.UnloadedAt == nil {
		unloaded := now
		c.UnloadedAt = &unloaded
		s.audit = append(s.audit, &AuditEvent{
			ID:             StableID("aud", "unload", id, now.Format(time.RFC3339)),
			Type:           "confirmation_unloaded",
			ConfirmationID: id,
			PersonID:       c.PersonID,
			Reason:         "confirmation view was unloaded",
			OccurredAt:     now,
		})
	}
	cp := *c
	return &cp, nil
}

func (s *Service) RecordResult(id string, req ResultRequest) (*RecordResult, error) {
	req.Source = strings.TrimSpace(req.Source)
	req.Outcome = strings.TrimSpace(req.Outcome)
	if req.Source == "" || req.Outcome == "" {
		return nil, NewError("validation_error", "result is incomplete", "source and outcome are required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c, ok := s.confirmations[id]
	if !ok {
		return nil, NewError("not_found", "confirmation not found", "no confirmation exists with id "+id)
	}
	now := s.nowUTC()
	receivedAt := now
	if !req.ReceivedAt.IsZero() {
		receivedAt = req.ReceivedAt.UTC().Truncate(time.Second)
	}
	prior := s.resultsForLocked(id)
	contradictory := false
	for _, p := range prior {
		if !strings.EqualFold(p.Outcome, req.Outcome) {
			contradictory = true
			break
		}
	}
	late := receivedAt.After(c.DueAt)
	auditOnly := c.CancelledAt != nil || c.UnloadedAt != nil || c.Status == StatusExpired
	applied := !auditOnly && !late
	r := &ResultSource{
		ID:               StableID("res", id, strconv.Itoa(len(prior)+1), req.Source, req.Outcome, receivedAt.Format(time.RFC3339Nano)),
		ConfirmationID:   id,
		Source:           req.Source,
		Outcome:          req.Outcome,
		ReceivedAt:       receivedAt,
		IngestedAt:       now,
		Late:             late,
		Applied:          applied,
		AuditOnly:        auditOnly,
		ContradictsPrior: contradictory,
	}
	s.results = append(s.results, r)
	if !auditOnly {
		switch {
		case contradictory:
			c.Contested = true
			c.ResultState = "contested"
		case late:
			c.ResultState = "late"
		default:
			c.ResultState = "accepted"
		}
	}
	reason := ""
	switch {
	case auditOnly:
		reason = "confirmation task was cancelled or unloaded; result was recorded in audit only"
	case late:
		reason = "result arrived after the confirmation due date; it was not applied"
	case contradictory:
		reason = "result contradicts an existing source; both sources were retained"
	}
	details := map[string]any{
		"result_id":     r.ID,
		"received_at":   r.ReceivedAt,
		"late":          r.Late,
		"audit_only":    r.AuditOnly,
		"contradictory": contradictory,
	}
	if contradictory {
		details["prior_source_ids"] = priorSourceIDs(prior)
		details["retained_source_ids"] = append(priorSourceIDs(prior), r.ID)
	}
	s.audit = append(s.audit, &AuditEvent{
		ID:             StableID("aud", "result", r.ID),
		Type:           "training_result_received",
		ConfirmationID: id,
		PersonID:       c.PersonID,
		Reason:         reason,
		Source:         r.Source,
		Outcome:        r.Outcome,
		Late:           r.Late,
		AuditOnly:      r.AuditOnly,
		Details:        details,
		OccurredAt:     now,
	})
	out := &RecordResult{
		Result:        *r,
		Contradictory: contradictory,
		AuditOnly:     auditOnly,
		Reason:        reason,
	}
	if contradictory {
		out.ExistingSources = prior
	}
	return out, nil
}

func priorSourceIDs(results []ResultSource) []string {
	out := make([]string, 0, len(results))
	for _, r := range results {
		out = append(out, r.ID)
	}
	return out
}

func (s *Service) ensureRemindersLocked(c *Confirmation) {
	thresholds := []int{30, 7, 1}
	for _, days := range thresholds {
		id := StableID("rem", c.ID, strconv.Itoa(days))
		if _, exists := s.reminders[id]; exists {
			continue
		}
		s.reminders[id] = &Reminder{
			ID:             id,
			ConfirmationID: c.ID,
			PersonID:       c.PersonID,
			ThresholdDays:  days,
			ScheduledFor:   c.DueAt.AddDate(0, 0, -days),
			Status:         "pending",
		}
	}
}

func (s *Service) cancelPendingRemindersLocked(confirmationID string) {
	for _, r := range s.reminders {
		if r.ConfirmationID == confirmationID && r.Status == "pending" {
			r.Status = "cancelled"
		}
	}
}

func (s *Service) DispatchReminders(at time.Time) (*ReminderDispatchResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	now := s.nowUTC()
	if !at.IsZero() {
		now = at.UTC().Truncate(time.Second)
	}
	confirmationIDs := make([]string, 0, len(s.confirmations))
	for id := range s.confirmations {
		confirmationIDs = append(confirmationIDs, id)
	}
	sort.Strings(confirmationIDs)
	for _, id := range confirmationIDs {
		c := s.confirmations[id]
		s.ensureRemindersLocked(c)
	}
	reminderIDs := make([]string, 0, len(s.reminders))
	for id := range s.reminders {
		reminderIDs = append(reminderIDs, id)
	}
	sort.Strings(reminderIDs)
	out := &ReminderDispatchResult{Reminders: make([]Reminder, 0)}
	for _, id := range reminderIDs {
		r := s.reminders[id]
		c, ok := s.confirmations[r.ConfirmationID]
		if !ok {
			continue
		}
		effective := s.effectiveStatusLocked(c)
		if effective != StatusPending && effective != StatusEvidenceMissing {
			if r.Status == "pending" {
				r.Status = "cancelled"
			}
			continue
		}
		if r.ScheduledFor.After(now) {
			continue
		}
		if r.Status == "dispatched" {
			out.DuplicateSkipped++
			continue
		}
		if r.Status != "pending" {
			continue
		}
		dispatchedAt := now
		r.Status = "dispatched"
		r.DispatchedAt = &dispatchedAt
		out.DispatchedCount++
		out.DispatchedIDs = append(out.DispatchedIDs, r.ID)
		s.audit = append(s.audit, &AuditEvent{
			ID:             StableID("aud", "reminder", r.ID),
			Type:           "expiry_reminder_dispatched",
			ConfirmationID: c.ID,
			PersonID:       c.PersonID,
			Reason:         fmt.Sprintf("training confirmation is due in %d days", r.ThresholdDays),
			OccurredAt:     now,
			Details:        map[string]any{"reminder_id": r.ID, "threshold_days": r.ThresholdDays},
		})
	}
	for _, id := range reminderIDs {
		out.Reminders = append(out.Reminders, *s.reminders[id])
	}
	return out, nil
}

func (s *Service) Reminders() []Reminder {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]Reminder, 0, len(s.reminders))
	for _, r := range s.reminders {
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ScheduledFor.Equal(out[j].ScheduledFor) {
			return out[i].ID < out[j].ID
		}
		return out[i].ScheduledFor.Before(out[j].ScheduledFor)
	})
	return out
}

func (s *Service) AuditEvents(confirmationID string) []AuditEvent {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]AuditEvent, 0, len(s.audit))
	for _, e := range s.audit {
		if confirmationID != "" && e.ConfirmationID != confirmationID {
			continue
		}
		out = append(out, *e)
	}
	return out
}
