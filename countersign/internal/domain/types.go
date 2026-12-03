package domain

import "time"

// Decision 是单个审查人对某一项给出的结论。
type Decision string

const (
	DecisionApprove    Decision = "approve"    // 同意
	DecisionReject     Decision = "reject"     // 不同意
	DecisionSupplement Decision = "supplement" // 待补充材料/说明
)

func ValidDecision(d Decision) bool {
	switch d {
	case DecisionApprove, DecisionReject, DecisionSupplement:
		return true
	}
	return false
}

// ItemStatus 是汇总页上审查项的归类。
type ItemStatus string

const (
	StatusPending    ItemStatus = "pending"    // 尚无有效意见
	StatusSupplement ItemStatus = "supplement" // 存在待补充
	StatusConflict   ItemStatus = "conflict"   // 有效意见之间存在分歧
	StatusResolved   ItemStatus = "resolved"   // 已解决（一致同意）
	StatusRejected   ItemStatus = "rejected"   // 一致不同意
)

// OpinionVersion 是一条会签意见的一个历史版本，只追加、不删除。
type OpinionVersion struct {
	Seq       int       `json:"seq"`
	Reviewer  string    `json:"reviewer"`
	Decision  Decision  `json:"decision"`
	Comment   string    `json:"comment"`
	CreatedAt time.Time `json:"createdAt"`
	Withdrawn bool      `json:"withdrawn"`
}

// Opinion 汇总某位审查人对某一项的当前意见及其全部历史版本。
type Opinion struct {
	Reviewer string           `json:"reviewer"`
	Current  *OpinionVersion  `json:"current"`
	Versions []OpinionVersion `json:"versions"`
}

// SupplementNote 是用户针对审查项补充的说明，只作用于目标条目。
type SupplementNote struct {
	ID        string    `json:"id"`
	Author    string    `json:"author"`
	Content   string    `json:"content"`
	TargetID  string    `json:"targetId"`
	CreatedAt time.Time `json:"createdAt"`
}

// ItemEvent 记录审查项自身的事件（关闭/重开等）。
type ItemEvent struct {
	Kind      string    `json:"kind"`
	Actor     string    `json:"actor"`
	Detail    string    `json:"detail"`
	CreatedAt time.Time `json:"createdAt"`
}

// Item 是一条被会签的审查项。
type Item struct {
	ID          string              `json:"id"`
	Title       string              `json:"title"`
	Content     string              `json:"content"`
	Closed      bool                `json:"closed"`
	Opinions    map[string]*Opinion `json:"opinions"`
	Supplements []SupplementNote    `json:"supplements"`
	Events      []ItemEvent         `json:"events"`
	CreatedAt   time.Time           `json:"createdAt"`
	UpdatedAt   time.Time           `json:"updatedAt"`
}

// EffectiveDecision 取审查人的当前有效结论；已撤回或无意见时返回 false。
func (it *Item) EffectiveDecision(reviewer string) (Decision, bool) {
	op, ok := it.Opinions[reviewer]
	if !ok || op.Current == nil || op.Current.Withdrawn {
		return "", false
	}
	return op.Current.Decision, true
}

// EffectiveOpinions 返回全部当前有效（未撤回）的意见，按审查人排序由调用方处理。
func (it *Item) EffectiveOpinions() []*OpinionVersion {
	out := make([]*OpinionVersion, 0, len(it.Opinions))
	for _, op := range it.Opinions {
		if op.Current != nil && !op.Current.Withdrawn {
			out = append(out, op.Current)
		}
	}
	return out
}
