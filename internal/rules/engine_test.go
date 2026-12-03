package rules

import "testing"

func TestLevelForAmountBoundaries(t *testing.T) {
	cases := []struct {
		amount float64
		want   Level
	}{
		{0, LevelL1},
		{499999, LevelL1},
		{500000, LevelL2},
		{4999999, LevelL2},
		{5000000, LevelL3},
		{99999999, LevelL3},
	}
	for _, tc := range cases {
		if got := LevelForAmount(tc.amount); got != tc.want {
			t.Fatalf("LevelForAmount(%v) = %s, want %s", tc.amount, got, tc.want)
		}
	}
}

func TestEvaluateServiceLowAmountStaysL1(t *testing.T) {
	resp := Evaluate(EvaluateRequest{Category: CatService, Amount: 100000})
	if resp.RiskLevel != LevelL1 {
		t.Fatalf("服务类低金额风险等级 = %s, want L1", resp.RiskLevel)
	}
	if resp.RiskScore != 40 {
		t.Fatalf("服务类 L1 风险分 = %d, want 40", resp.RiskScore)
	}
	// 服务类目录中不存在货物/工程专属项，且 L2/L3 控制项必须隐藏。
	visible := visibleIDs(resp)
	for _, id := range []string{"D02", "C04", "A02", "D03", "C05", "A05"} {
		if visible[id] {
			t.Fatalf("控制项 %s 在服务类 L1 下不应可见", id)
		}
	}
	wantRequired := []string{"D01", "C01", "C02", "A01", "A03"}
	if !sameSet(resp.RequiredIDs, wantRequired) {
		t.Fatalf("服务类 L1 必填项 = %v, want %v", resp.RequiredIDs, wantRequired)
	}
}

func TestEvaluateGoodsLowAmountEscalatesByScore(t *testing.T) {
	resp := Evaluate(EvaluateRequest{Category: CatGoods, Amount: 100000})
	// 金额基础等级为 L1，但货物类 L1 可见项累计 50 分，超过 L2 分数线 45。
	if resp.BaseLevel != LevelL1 || resp.RiskLevel != LevelL2 {
		t.Fatalf("货物类低金额 base=%s effective=%s, want L1/L2", resp.BaseLevel, resp.RiskLevel)
	}
	if resp.RiskScore != 115 {
		t.Fatalf("货物类升级后风险分 = %d, want 115", resp.RiskScore)
	}
}

func TestEvaluateAmountChangeRecomputesRequiredBranch(t *testing.T) {
	low := Evaluate(EvaluateRequest{Category: CatService, Amount: 400000})
	high := Evaluate(EvaluateRequest{Category: CatService, Amount: 6000000})
	if low.RiskLevel != LevelL1 || high.RiskLevel != LevelL3 {
		t.Fatalf("金额调整后分支 low=%s high=%s, want L1/L3", low.RiskLevel, high.RiskLevel)
	}
	lowSet := toSet(low.RequiredIDs)
	for _, id := range []string{"D05", "C05", "C06", "A05"} {
		if lowSet[id] {
			t.Fatalf("低金额分支不应包含新必填项 %s", id)
		}
	}
	for _, id := range []string{"D05", "C05", "C06", "A05"} {
		if !contains(high.RequiredIDs, id) {
			t.Fatalf("金额升到 L3 后新必填项 %s 未进入 RequiredIDs: %v", id, high.RequiredIDs)
		}
	}
	// 高风险控制项触发附加说明。
	for _, id := range []string{"D05", "C05", "A05"} {
		if !contains(high.RequiredExplainIDs, id) {
			t.Fatalf("控制项 %s 应触发附加说明", id)
		}
	}
}

func TestHiddenAnswersAreCompatibleAndRetained(t *testing.T) {
	// 高金额下作答 L3 控制项，随后金额下调使其隐藏；作答仍由调用方保留，
	// 重新升级后仍可被识别为已作答，说明历史兼容说明不会被引擎丢弃。
	answers := map[string]Answer{
		"C05": {Value: "yes", Explain: "已由法务确认争议解决条款"},
		"D01": {Value: "yes"},
	}
	high := Evaluate(EvaluateRequest{Category: CatService, Amount: 6000000, Answers: answers})
	state := findState(high, "C05")
	if state == nil || !state.Answered {
		t.Fatalf("L3 分支下 C05 应为已作答状态")
	}
	low := Evaluate(EvaluateRequest{Category: CatService, Amount: 100000, Answers: answers})
	state = findState(low, "C05")
	if state == nil || state.Visible {
		t.Fatalf("降级后 C05 应隐藏，而不是被删除")
	}
	again := Evaluate(EvaluateRequest{Category: CatService, Amount: 6000000, Answers: answers})
	state = findState(again, "C05")
	if state == nil || !state.Answered || answers["C05"].Explain == "" {
		t.Fatalf("重新升级后 C05 的历史作答与附加说明应保留")
	}
}

func TestValidateSubmitBlocksMissingRequiredAndExplain(t *testing.T) {
	req := SubmitRequest{
		Category: CatService,
		Amount:   6000000,
		Answers: map[string]Answer{
			"D01": {Value: "yes"},
			"C05": {Value: "yes"}, // 缺少附加说明
		},
	}
	resp := ValidateSubmit(req)
	if resp.Allowed {
		t.Fatalf("存在未完成必填项时不应允许提交")
	}
	if !contains(resp.Missing, "C05") {
		t.Fatalf("缺少附加说明的 C05 应出现在 Missing 中: %v", resp.Missing)
	}

	full := Evaluate(EvaluateRequest{Category: CatService, Amount: 6000000})
	complete := map[string]Answer{}
	for _, id := range full.RequiredIDs {
		item, _ := FindItem(id)
		complete[id] = Answer{Value: "yes", Explain: explainIfNeeded(item)}
	}
	ok := ValidateSubmit(SubmitRequest{Category: CatService, Amount: 6000000, Answers: complete})
	if !ok.Allowed {
		t.Fatalf("全部必填项与附加说明完成后应允许提交: %v", ok.Reasons)
	}
}

func explainIfNeeded(item ControlItem) string {
	if item.RequiresExplain {
		return "附加说明已填写"
	}
	return ""
}

func visibleIDs(resp EvaluateResponse) map[string]bool {
	m := map[string]bool{}
	for _, item := range resp.Items {
		m[item.ID] = item.Visible
	}
	return m
}

func findState(resp EvaluateResponse, id string) *ItemState {
	for i := range resp.Items {
		if resp.Items[i].ID == id {
			return &resp.Items[i]
		}
	}
	return nil
}

func contains(ids []string, target string) bool {
	for _, id := range ids {
		if id == target {
			return true
		}
	}
	return false
}

func toSet(ids []string) map[string]bool {
	m := map[string]bool{}
	for _, id := range ids {
		m[id] = true
	}
	return m
}

func sameSet(got []string, want []string) bool {
	if len(got) != len(want) {
		return false
	}
	gotSet := toSet(got)
	for _, id := range want {
		if !gotSet[id] {
			return false
		}
	}
	return true
}
