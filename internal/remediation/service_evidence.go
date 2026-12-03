package remediation

import "fmt"

// RemoveEvidence 软删除一条复核证据。
// 所有引用该证据的计划项（可能分布在多个计划中）都回到待复核；
// 证据记录与各计划历史均保留，不做物理删除。
func (s *Service) RemoveEvidence(evidenceID string, expectedVersion int) ([]string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var affected []string
	var targetPlan *Plan
	for _, plan := range s.plans {
		for _, item := range plan.Items {
			for idx := range item.Evidence {
				evidence := &item.Evidence[idx]
				if evidence.ID != evidenceID || evidence.DeletedAt != nil {
					continue
				}
				if targetPlan == nil {
					targetPlan = plan
				}
				if expectedVersion != 0 && plan == targetPlan && expectedVersion != plan.Version {
					return nil, fmt.Errorf("%w: expected %d got %d", ErrConflict, expectedVersion, plan.Version)
				}
				now := s.clock.Now()
				evidence.DeletedAt = &now
				previous := item.Status
				item.Status = ItemPendingReview
				item.UpdatedAt = now
				plan.Version++
				plan.UpdatedAt = now
				s.appendHistory(plan, HistoryEvidenceRemoved,
					fmt.Sprintf("证据 %s 被删除，计划项 %s %s → %s（记录保留）",
						evidenceID, item.ID, previous, ItemPendingReview))
				affected = append(affected, item.ID)
			}
		}
	}
	if targetPlan == nil {
		return nil, fmt.Errorf("%w: evidence %s", ErrNotFound, evidenceID)
	}
	return affected, nil
}

// RemoveEvidenceByReference 按引用标识删除证据（例如外部附件失效），
// 同样级联到所有计划中的全部依赖项并保留历史。
func (s *Service) RemoveEvidenceByReference(reference string) ([]string, error) {
	if reference == "" {
		return nil, fmt.Errorf("%w: reference is required", ErrValidation)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var affected []string
	found := false
	for _, plan := range s.plans {
		for _, item := range plan.Items {
			for idx := range item.Evidence {
				evidence := &item.Evidence[idx]
				if evidence.Reference != reference || evidence.DeletedAt != nil {
					continue
				}
				found = true
				now := s.clock.Now()
				evidence.DeletedAt = &now
				previous := item.Status
				item.Status = ItemPendingReview
				item.UpdatedAt = now
				plan.Version++
				plan.UpdatedAt = now
				s.appendHistory(plan, HistoryEvidenceRemoved,
					fmt.Sprintf("证据引用 %s 失效，计划项 %s %s → %s（记录保留）",
						reference, item.ID, previous, ItemPendingReview))
				affected = append(affected, item.ID)
			}
		}
	}
	if !found {
		return nil, fmt.Errorf("%w: reference %s", ErrNotFound, reference)
	}
	return affected, nil
}
