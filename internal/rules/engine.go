package rules

import "sort"

// 金额阈值（人民币元），决定金额维度的基础风险分支。
const (
	AmountThresholdL2 = 500000
	AmountThresholdL3 = 5000000
)

// 风险分阈值，分数维度单独分级后与金额分支取更严格者。
// 阈值按全目录累计分校准：服务类 L1 为 40 分保持 L1；货物/工程类 L1 为 50 分，
// 会因分数升级到 L2；L2 累计约 95-115 分，L3 累计约 185-205 分。
const (
	ScoreThresholdL2 = 45
	ScoreThresholdL3 = 140
)

// LevelForAmount 按采购金额返回基础风险等级。
func LevelForAmount(amount float64) Level {
	switch {
	case amount >= AmountThresholdL3:
		return LevelL3
	case amount >= AmountThresholdL2:
		return LevelL2
	default:
		return LevelL1
	}
}

// LevelForScore 按当前可见控制项累计风险分返回等级。
func LevelForScore(score int) Level {
	switch {
	case score >= ScoreThresholdL3:
		return LevelL3
	case score >= ScoreThresholdL2:
		return LevelL2
	default:
		return LevelL1
	}
}

func maxLevel(a, b Level) Level {
	if a > b {
		return a
	}
	return b
}

// Evaluate 依据采购类别、金额和历史作答计算风险分支与控制项状态。
// 金额或作答变化都会触发重算；风险分支变化时新必填项即时进入 RequiredIDs。
func Evaluate(req EvaluateRequest) EvaluateResponse {
	base := LevelForAmount(req.Amount)

	// 定点重算：等级改变会改变可见项，可见项又改变风险分，直到稳定。
	effective := base
	for iter := 0; iter < 4; iter++ {
		score := 0
		for _, item := range Catalog {
			if item.appliesTo(req.Category) && item.MinLevel <= effective {
				score += item.Score
			}
		}
		next := maxLevel(base, LevelForScore(score))
		if next == effective {
			break
		}
		effective = next
	}

	resp := EvaluateResponse{
		Category:  req.Category,
		Amount:    req.Amount,
		BaseLevel: base,
		RiskLevel: effective,
		RiskLabel: effective.Label(),
	}

	requiredIDs := make([]string, 0)
	explainIDs := make([]string, 0)
	items := make([]ItemState, 0, len(Catalog))
	for _, item := range Catalog {
		applies := item.appliesTo(req.Category)
		visible := applies && item.MinLevel <= effective
		required := visible
		answer, hasAnswer := req.Answers[item.ID]
		state := ItemState{
			ControlItem: item,
			Required:    required,
			Visible:     visible,
			Answered:    hasAnswer && answer.Value != "",
		}
		if visible {
			resp.RiskScore += item.Score
			requiredIDs = append(requiredIDs, item.ID)
			if item.RequiresExplain {
				explainIDs = append(explainIDs, item.ID)
			}
		}
		items = append(items, state)
	}

	resp.ScoreLevel = LevelForScore(resp.RiskScore)
	resp.Items = items
	resp.RequiredIDs = requiredIDs
	resp.RequiredExplainIDs = explainIDs
	return resp
}

// ValidateSubmit 在服务端按当前金额/类别复核：必填项与触发的附加说明都必须完成。
func ValidateSubmit(req SubmitRequest) SubmitResponse {
	evaluation := Evaluate(EvaluateRequest{
		Category: req.Category,
		Amount:   req.Amount,
		Answers:  req.Answers,
	})
	resp := SubmitResponse{Allowed: true, RiskLevel: evaluation.RiskLevel}

	missingSet := map[string]bool{}
	for _, state := range evaluation.Items {
		if !state.Required {
			continue
		}
		answer := req.Answers[state.ID]
		if answer.Value == "" {
			missingSet[state.ID] = true
			resp.Reasons = append(resp.Reasons, state.Title+" 尚未作答")
		}
		if state.RequiresExplain && answer.Explain == "" {
			missingSet[state.ID] = true
			resp.Reasons = append(resp.Reasons, state.Title+" 缺少附加说明："+state.ExplainLabel)
		}
	}

	for id := range missingSet {
		resp.Missing = append(resp.Missing, id)
	}
	sort.Strings(resp.Missing)
	if len(resp.Missing) > 0 {
		resp.Allowed = false
	}
	return resp
}
