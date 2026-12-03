package domain

import "sort"

// ItemSummary 是单个审查项的汇总结果。
type ItemSummary struct {
	ItemID          string     `json:"itemId"`
	Status          ItemStatus `json:"status"`
	ReviewerCount   int        `json:"reviewerCount"`
	EffectiveCount  int        `json:"effectiveCount"`
	ApproveCount    int        `json:"approveCount"`
	RejectCount     int        `json:"rejectCount"`
	SupplementCount int        `json:"supplementCount"`
	WithdrawnCount  int        `json:"withdrawnCount"`
	Passed          bool       `json:"passed"`
	Conflicts       []Conflict `json:"conflicts"`
}

// Conflict 描述同一项上两个相互冲突的有效意见，冲突时并列展示。
type Conflict struct {
	ReviewerA string   `json:"reviewerA"`
	ReviewerB string   `json:"reviewerB"`
	DecisionA Decision `json:"decisionA"`
	DecisionB Decision `json:"decisionB"`
}

// Summary 是整个会签的汇总页数据。
type Summary struct {
	Groups map[ItemStatus][]*ItemSummary `json:"groups"`
	Counts map[ItemStatus]int            `json:"counts"`
	Passed int                           `json:"passed"`
	Total  int                           `json:"total"`
}

// ComputeItem 依据当前全部意见重新计算单个审查项的汇总。
// 任何意见更新、撤回都必须重新走该函数，避免沿用旧的通过状态。
func ComputeItem(it *Item) ItemSummary {
	s := ItemSummary{ItemID: it.ID, ReviewerCount: len(it.Opinions)}

	type pair struct {
		reviewer string
		decision Decision
	}
	effective := make([]pair, 0, len(it.Opinions))
	reviewers := make([]string, 0, len(it.Opinions))
	for reviewer := range it.Opinions {
		reviewers = append(reviewers, reviewer)
	}
	sort.Strings(reviewers)

	for _, reviewer := range reviewers {
		op := it.Opinions[reviewer]
		if op.Current == nil {
			continue
		}
		if op.Current.Withdrawn {
			s.WithdrawnCount++
			continue
		}
		s.EffectiveCount++
		switch op.Current.Decision {
		case DecisionApprove:
			s.ApproveCount++
		case DecisionReject:
			s.RejectCount++
		case DecisionSupplement:
			s.SupplementCount++
		}
		effective = append(effective, pair{reviewer, op.Current.Decision})
	}

	// 冲突：有效意见结论不完全一致，两两配对并列展示。
	decisionSet := map[Decision]struct{}{}
	for _, p := range effective {
		decisionSet[p.decision] = struct{}{}
	}
	if len(decisionSet) > 1 {
		for i := 0; i < len(effective); i++ {
			for j := i + 1; j < len(effective); j++ {
				if effective[i].decision != effective[j].decision {
					s.Conflicts = append(s.Conflicts, Conflict{
						ReviewerA: effective[i].reviewer,
						ReviewerB: effective[j].reviewer,
						DecisionA: effective[i].decision,
						DecisionB: effective[j].decision,
					})
				}
			}
		}
	}

	switch {
	case s.EffectiveCount == 0:
		s.Status = StatusPending
	case s.SupplementCount > 0:
		// 有人要求补充材料，且结论不一致时优先暴露分歧。
		if len(decisionSet) > 1 {
			s.Status = StatusConflict
		} else {
			s.Status = StatusSupplement
		}
	case len(decisionSet) > 1:
		s.Status = StatusConflict
	case s.EffectiveCount < s.ReviewerCount:
		// 仍有审查人未表态或已撤回：撤回同意后不得维持通过，
		// 项回到待处理状态直到重新形成完整会签。
		s.Status = StatusPending
	case s.RejectCount == s.EffectiveCount:
		s.Status = StatusRejected
	case s.ApproveCount == s.EffectiveCount:
		s.Status = StatusResolved
	default:
		s.Status = StatusPending
	}

	// 只有全部有效意见一致同意才算通过；撤回任一同意即不再满足，
	// 历史版本仍然保留，但通过状态不会被维持。
	s.Passed = s.Status == StatusResolved
	return s
}

// ComputeAll 重新计算所有审查项并按汇总分组返回。
func ComputeAll(items []*Item) Summary {
	out := Summary{
		Groups: map[ItemStatus][]*ItemSummary{},
		Counts: map[ItemStatus]int{},
		Total:  len(items),
	}
	for _, status := range []ItemStatus{
		StatusPending, StatusSupplement, StatusConflict, StatusResolved, StatusRejected,
	} {
		out.Groups[status] = []*ItemSummary{}
		out.Counts[status] = 0
	}

	ids := make([]string, 0, len(items))
	byID := map[string]*Item{}
	for _, it := range items {
		ids = append(ids, it.ID)
		byID[it.ID] = it
	}
	sort.Strings(ids)

	for _, id := range ids {
		s := ComputeItem(byID[id])
		out.Groups[s.Status] = append(out.Groups[s.Status], &s)
		out.Counts[s.Status]++
		if s.Passed {
			out.Passed++
		}
	}
	return out
}
