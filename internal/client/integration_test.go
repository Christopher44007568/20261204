package client

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"a11yremediation/internal/httpapi"
	"a11yremediation/internal/remediation"
)

type planPayload struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Items   []struct {
		ID     string `json:"id"`
		Status string `json:"status"`
	} `json:"items"`
}

func TestRemediationPlanFlowWithRetryAndEntryGuard(t *testing.T) {
	svc := remediation.NewService()
	faults := httpapi.NewFaultPolicy()
	server := httptest.NewServer(httpapi.NewServer(svc, faults).Handler())
	defer server.Close()

	cli := New(Config{BaseURL: server.URL, MaxRetries: 4, BaseBackoff: time.Millisecond})
	ctx := context.Background()

	// 登记审查发现（注入两次瞬时故障，验证重试后成功）。
	faults.InjectFailures("POST", "/api/v1/findings", 2)
	status, findingRaw, err := cli.Do(ctx, "POST", "/api/v1/findings", map[string]string{
		"page": "/checkout", "severity": "critical", "wcag": "2.1.1", "title": "键盘陷阱",
	})
	if err != nil || status != 201 {
		t.Fatalf("create finding: status=%d err=%v", status, err)
	}
	var finding struct {
		ID string `json:"id"`
	}
	mustDecode(t, findingRaw, &finding)

	// 两个并行计划引用同一问题，各自独立记录完成条件。
	_, planARaw, err := cli.Do(ctx, "POST", "/api/v1/plans", map[string]string{"name": "计划A"})
	if err != nil {
		t.Fatalf("create plan A: %v", err)
	}
	var planA planPayload
	mustDecode(t, planARaw, &planA)
	_, planBRaw, err := cli.Do(ctx, "POST", "/api/v1/plans", map[string]string{"name": "计划B"})
	if err != nil {
		t.Fatalf("create plan B: %v", err)
	}
	var planB planPayload
	mustDecode(t, planBRaw, &planB)

	attach := func(planID string, steps, evidence int) string {
		_, raw, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planID+"/items", map[string]any{
			"findingId": finding.ID, "requiredSteps": steps, "requiredEvidence": evidence,
		})
		if err != nil {
			t.Fatalf("attach: %v", err)
		}
		var item struct {
			ID string `json:"id"`
		}
		mustDecode(t, raw, &item)
		return item.ID
	}
	itemA := attach(planA.ID, 1, 1)
	itemB := attach(planB.ID, 1, 1)

	// 计划A：步骤 → 证据 → 复核失败 → 阻止关闭 → 重新证据 → 复核通过 → 关闭。
	_, stepRaw, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/items/"+itemA+"/steps",
		map[string]string{"description": "修复焦点顺序", "owner": "dev"})
	if err != nil {
		t.Fatalf("add step: %v", err)
	}
	var step struct {
		ID string `json:"id"`
	}
	mustDecode(t, stepRaw, &step)
	if _, _, err := cli.Do(ctx, "PUT",
		"/api/v1/plans/"+planA.ID+"/items/"+itemA+"/steps/"+step.ID,
		map[string]any{"description": "修复焦点顺序", "owner": "dev", "done": true}); err != nil {
		t.Fatalf("update step: %v", err)
	}
	_, evidenceRaw, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/items/"+itemA+"/evidence",
		map[string]string{"kind": "screenshot", "reference": "shot-1"})
	if err != nil {
		t.Fatalf("add evidence: %v", err)
	}
	var evidence struct {
		ID string `json:"id"`
	}
	mustDecode(t, evidenceRaw, &evidence)

	status, _, err = cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/items/"+itemA+"/reviews",
		map[string]any{"reviewer": "qa", "passed": false, "comment": "焦点仍丢失"})
	if err == nil || status != 422 {
		t.Fatalf("failed review must return 422, got status=%d err=%v", status, err)
	}
	status, _, err = cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/close", map[string]any{})
	if err == nil || status != 409 {
		t.Fatalf("close must be blocked with 409, got status=%d err=%v", status, err)
	}
	if _, _, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/items/"+itemA+"/evidence",
		map[string]string{"kind": "screenshot", "reference": "shot-2"}); err != nil {
		t.Fatalf("re-add evidence: %v", err)
	}
	_, _, err = cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/items/"+itemA+"/reviews",
		map[string]any{"reviewer": "qa", "passed": true, "comment": "确认修复"})
	if err != nil {
		t.Fatalf("passing review: %v", err)
	}
	_, closedRaw, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planA.ID+"/close", map[string]any{})
	if err != nil {
		t.Fatalf("close plan A: %v", err)
	}
	var closedA planPayload
	mustDecode(t, closedRaw, &closedA)
	if closedA.Status != "closed" {
		t.Fatalf("plan A should be closed, got %s", closedA.Status)
	}

	// 计划B 不受计划A 影响，仍为 open 且无法关闭。
	_, planBRaw2, err := cli.Do(ctx, "GET", "/api/v1/plans/"+planB.ID, nil)
	if err != nil {
		t.Fatalf("get plan B: %v", err)
	}
	mustDecode(t, planBRaw2, &planB)
	if planB.Status != "open" || planB.Items[0].Status != "open" {
		t.Fatalf("plan B must stay independent open, got %+v", planB)
	}

	// 并行入口：入口1 已确认 closed，迟到的旧响应不能覆盖；旧响应保留在历史中。
	store := NewEntryStore()
	entry1 := store.Entry("entry-1")
	entry2 := store.Entry("entry-2")
	if _, _, err := entry1.ApplyResponse(planA.ID, "reviewing", closedA.Version-1); err != nil {
		t.Fatalf("apply reviewing: %v", err)
	}
	if _, _, err := entry1.ApplyResponse(planA.ID, "closed", closedA.Version); err != nil {
		t.Fatalf("apply closed: %v", err)
	}
	// 模拟重试产生的迟到响应（更晚到达但状态更旧）。
	if _, _, err := entry1.ApplyResponse(planA.ID, "open", closedA.Version-1); err == nil {
		t.Fatal("late open response must not overwrite closed")
	}
	current, _ := entry1.Current()
	if current.Status != "closed" {
		t.Fatalf("closed confirmation must survive late response, got %s", current.Status)
	}
	if len(entry1.History()) != 3 || entry1.History()[2].Applied {
		t.Fatalf("late response must be recorded in history as not applied: %+v", entry1.History())
	}

	// 入口2 独立处理计划B，互不干扰。
	if _, _, err := entry2.ApplyResponse(planB.ID, "open", planB.Version); err != nil {
		t.Fatalf("entry2 apply: %v", err)
	}
	snapshot := store.SnapshotEntries()
	if snapshot["entry-1"].Status != "closed" || snapshot["entry-2"].Status != "open" {
		t.Fatalf("parallel entries must keep independent states: %+v", snapshot)
	}

	// 删除计划A 证据：计划项回到待复核，历史保留；计划B 有自己的证据不受影响。
	status, removedRaw, err := cli.Do(ctx, "DELETE", "/api/v1/evidence/"+evidence.ID, nil)
	if err != nil || status != 200 {
		t.Fatalf("remove evidence: status=%d err=%v", status, err)
	}
	var removed struct {
		AffectedItems []string `json:"affectedItems"`
		Status        string   `json:"status"`
	}
	mustDecode(t, removedRaw, &removed)
	if removed.Status != "pending_review" || len(removed.AffectedItems) != 1 {
		t.Fatalf("unexpected removal result: %+v", removed)
	}
	_, historyRaw, err := cli.Do(ctx, "GET", "/api/v1/plans/"+planA.ID+"/history", nil)
	if err != nil {
		t.Fatalf("get history: %v", err)
	}
	var history []struct {
		Kind string `json:"kind"`
	}
	mustDecode(t, historyRaw, &history)
	kinds := map[string]bool{}
	for _, event := range history {
		kinds[event.Kind] = true
	}
	for _, kind := range []string{"evidence_removed", "plan_closed", "review_submitted", "close_blocked"} {
		if !kinds[kind] {
			t.Fatalf("history must retain %s, got %+v", kind, kinds)
		}
	}

	// 计划B 仍可独立推进自己的整改流程。
	_, stepBRaw, _ := cli.Do(ctx, "POST", "/api/v1/plans/"+planB.ID+"/items/"+itemB+"/steps",
		map[string]string{"description": "B 的修复", "owner": "dev-b"})
	var stepB struct {
		ID string `json:"id"`
	}
	mustDecode(t, stepBRaw, &stepB)
	if _, _, err := cli.Do(ctx, "PUT",
		"/api/v1/plans/"+planB.ID+"/items/"+itemB+"/steps/"+stepB.ID,
		map[string]any{"description": "B 的修复", "owner": "dev-b", "done": true}); err != nil {
		t.Fatalf("update step B: %v", err)
	}
	if _, _, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planB.ID+"/items/"+itemB+"/evidence",
		map[string]string{"kind": "report", "reference": "b-ev-1"}); err != nil {
		t.Fatalf("evidence B: %v", err)
	}
	if _, _, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planB.ID+"/items/"+itemB+"/reviews",
		map[string]any{"reviewer": "qa", "passed": true, "comment": "B 通过"}); err != nil {
		t.Fatalf("review B: %v", err)
	}
	if _, _, err := cli.Do(ctx, "POST", "/api/v1/plans/"+planB.ID+"/close", map[string]any{}); err != nil {
		t.Fatalf("close plan B: %v", err)
	}
}

func mustDecode(t *testing.T, raw []byte, target any) {
	t.Helper()
	if err := decodeJSON(raw, target); err != nil {
		t.Fatalf("decode: %v: %s", err, string(raw))
	}
}
