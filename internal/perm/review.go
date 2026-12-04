package perm

import (
	"fmt"
	"sort"
	"time"
)

// seedReviewItemsLocked creates stable open review items for every declared
// cell whose effective decision comes from the inherited layer. These are the
// initial "unhandled items with a source" shown by the queue entry.
func (s *Store) seedReviewItemsLocked(base time.Time) {
	for _, p := range s.listPluginsLocked() {
		for _, cap := range AllCapabilities {
			cell, err := s.evaluateLocked(p.ID, cap)
			if err != nil || cell.Source != SourceInherited || cell.Effective != DecisionAllow {
				continue
			}
			id := fmt.Sprintf("review:%s:%s:inherited", p.ID, cap)
			item := &ReviewItem{
				ID:          id,
				Kind:        ReviewInheritedGrant,
				Status:      ReviewOpen,
				PluginID:    p.ID,
				BuildID:     p.BuildID,
				Capability:  cap,
				Source:      SourceInherited,
				SourceLabel: SourceLabels[SourceInherited],
				SourceRef:   cell.SourceRef,
				Title:       fmt.Sprintf("%s 的 %s 权限来自继承策略", p.Name, cell.CapabilityLabel),
				Detail: fmt.Sprintf(
					"该插件清单声明了 %s，当前允许来自 %s（%s）。请在矩阵中确认、改为显式允许或撤回。",
					cell.CapabilityLabel, cell.SourceRef, p.Profile),
				Locator:   cell.Locator,
				Route:     LocatorRoute{View: "matrix", PluginID: p.ID, Capability: cap},
				CreatedAt: base.Add(time.Duration(30+len(s.reviewOrder)) * time.Minute),
				UpdatedAt: base.Add(time.Duration(30+len(s.reviewOrder)) * time.Minute),
				Version:   1,
			}
			s.reviews[id] = item
			s.reviewOrder = append(s.reviewOrder, id)
		}
	}
}

// ListReviews returns review items, optionally filtered by status.
func (s *Store) ListReviews(status string) []ReviewItem {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]ReviewItem, 0, len(s.reviewOrder))
	for _, id := range s.reviewOrder {
		r := s.reviews[id]
		if status != "" && string(r.Status) != status {
			continue
		}
		out = append(out, *r)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt.Before(out[j].CreatedAt) })
	return out
}

// GetReview returns one review item.
func (s *Store) GetReview(id string) (ReviewItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.reviews[id]
	if !ok {
		return ReviewItem{}, fmt.Errorf("%w: review %q", ErrNotFound, id)
	}
	return *r, nil
}

// LocateReview resolves a review item to its matrix coordinates.
func (s *Store) LocateReview(id string) (LocatorRoute, ReviewItem, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	r, ok := s.reviews[id]
	if !ok {
		return LocatorRoute{}, ReviewItem{}, fmt.Errorf("%w: review %q", ErrNotFound, id)
	}
	return r.Route, *r, nil
}

// LocateCell returns the canonical locator for a plugin/capability cell.
func (s *Store) LocateCell(pluginID string, cap Capability) (LocatorRoute, Cell, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	cell, err := s.evaluateLocked(pluginID, cap)
	if err != nil {
		return LocatorRoute{}, Cell{}, err
	}
	return LocatorRoute{View: "matrix", PluginID: pluginID, Capability: cap}, cell, nil
}

// resolveCellReviewsLocked marks every open review item pointing at a cell as
// resolved. Called while holding the write lock after an override change.
func (s *Store) resolveCellReviewsLocked(pluginID string, cap Capability, resolution string) {
	now := s.now()
	for _, id := range s.reviewOrder {
		r := s.reviews[id]
		if r.Status != ReviewOpen || r.PluginID != pluginID || r.Capability != cap {
			continue
		}
		r.Status = ReviewResolved
		r.Resolution = resolution
		r.UpdatedAt = now
		r.Version++
	}
}

// ResolveReview processes a queued item from any parallel entry. When decision
// is non-nil it also writes the explicit override for the located cell, so
// the matrix and the queue converge in one locked operation. The first caller
// wins; later parallel callers receive changed=false instead of an error.
func (s *Store) ResolveReview(id string, decision *Decision) (ReviewItem, *Cell, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.reviews[id]
	if !ok {
		return ReviewItem{}, nil, false, fmt.Errorf("%w: review %q", ErrNotFound, id)
	}
	if r.Status != ReviewOpen {
		return *r, nil, false, nil
	}
	var cell *Cell
	if decision != nil {
		c, err := s.setOverrideLocked(r.PluginID, r.Capability, *decision, OriginUser, "", "由待处理项入口处理")
		if err != nil {
			return ReviewItem{}, nil, false, err
		}
		cell = &c
		r.Resolution = "explicit_" + string(*decision)
	} else {
		r.Resolution = "reviewed"
		s.revision++
	}
	r.Status = ReviewResolved
	r.UpdatedAt = s.now()
	r.Version++
	return *r, cell, true, nil
}

// DismissReview closes an item without changing the policy.
func (s *Store) DismissReview(id string) (ReviewItem, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r, ok := s.reviews[id]
	if !ok {
		return ReviewItem{}, false, fmt.Errorf("%w: review %q", ErrNotFound, id)
	}
	if r.Status != ReviewOpen {
		return *r, false, nil
	}
	r.Status = ReviewDismissed
	r.Resolution = "dismissed"
	r.UpdatedAt = s.now()
	r.Version++
	s.revision++
	return *r, true, nil
}

// AddIncident enqueues a runtime failure (denied call or exhausted replay) as
// an unhandled item that can be relocated back to the exact matrix cell and
// the source that caused the failure.
func (s *Store) AddIncident(pluginID string, buildID string, cap Capability, source Source, sourceRef, title, detail string) ReviewItem {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.idSeq++
	id := fmt.Sprintf("incident-%d-%d", s.idSeq, s.now().UnixNano()%1_000_000)
	item := &ReviewItem{
		ID:          id,
		Kind:        ReviewRuntimeIncident,
		Status:      ReviewOpen,
		PluginID:    pluginID,
		BuildID:     buildID,
		Capability:  cap,
		Source:      source,
		SourceLabel: SourceLabels[source],
		SourceRef:   sourceRef,
		Title:       title,
		Detail:      detail,
		Locator:     locatorFor(pluginID, cap),
		Route:       LocatorRoute{View: "matrix", PluginID: pluginID, Capability: cap},
		CreatedAt:   s.now(),
		UpdatedAt:   s.now(),
		Version:     1,
	}
	s.reviews[id] = item
	s.reviewOrder = append(s.reviewOrder, id)
	s.revision++
	return *item
}

// addImportedReviewsLocked opens review items for restored explicit grants so
// the imported provenance remains locatable in the queue.
func (s *Store) addImportedReviewsLocked(batchID string, saved []Override) int {
	n := 0
	now := s.now()
	for _, ov := range saved {
		id := fmt.Sprintf("review:%s:%s:import:%s", ov.PluginID, ov.Capability, batchID)
		if _, exists := s.reviews[id]; exists {
			continue
		}
		item := &ReviewItem{
			ID:          id,
			Kind:        ReviewImportedGrant,
			Status:      ReviewOpen,
			PluginID:    ov.PluginID,
			BuildID:     ov.BuildID,
			Capability:  ov.Capability,
			Source:      SourceExplicit,
			SourceLabel: SourceLabels[SourceExplicit],
			SourceRef:   OriginImport + ":" + batchID,
			Title:       fmt.Sprintf("导入配置恢复了 %s 的 %s 显式授权", ov.PluginID, CapabilityLabels[ov.Capability]),
			Detail:      fmt.Sprintf("来源为导出配置批次 %s，原始决定：%s；请复核后保留或撤回。", batchID, ov.Decision),
			Locator:     locatorFor(ov.PluginID, ov.Capability),
			Route:       LocatorRoute{View: "matrix", PluginID: ov.PluginID, Capability: ov.Capability},
			CreatedAt:   now,
			UpdatedAt:   now,
			Version:     1,
		}
		s.reviews[id] = item
		s.reviewOrder = append(s.reviewOrder, id)
		n++
	}
	return n
}
