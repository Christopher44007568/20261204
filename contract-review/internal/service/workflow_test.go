package service

import (
	"testing"

	"contractreview/internal/domain"
	"contractreview/internal/rules"
	"contractreview/internal/store"
)

func newTestService(t *testing.T) *Service {
	t.Helper()
	return New(store.New(t.TempDir() + "/data.json"))
}

func bigSalesInput() CreateContractInput {
	return CreateContractInput{
		Name: "大宗销售合同", Type: domain.TypeSales, Amount: 1_500_000,
		Counterparty: "恒远集团", CounterpartyType: domain.PartyEnterprise,
	}
}

// 补件只重开依赖缺失材料的步骤，其他结论保留
func TestSupplementReopensOnlyDependentSteps(t *testing.T) {
	svc := newTestService(t)
	_, task, err := svc.CreateContract(bigSalesInput(), "张三")
	if err != nil {
		t.Fatal(err)
	}
	// 先交除法务意见书、董事会决议外的材料
	svc.SubmitMaterials(task.ID, []string{
		rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc,
		rules.MatBudgetProof, rules.MatRiskAssessment,
	}, "张三", "x.pdf")
	svc.Start(task.ID, "张三")
	pass := func(code string) {
		t.Helper()
		if _, err := svc.ReviewStep(task.ID, ReviewInput{StepCode: code, Conclusion: domain.ConclusionPass}, "张三"); err != nil {
			t.Fatalf("步骤 %s 通过失败: %v", code, err)
		}
	}
	pass(rules.StepIntake)
	pass(rules.StepQualify)
	pass(rules.StepFinance)
	pass(rules.StepRisk)

	// 法务步骤挂起并发起补件
	if _, err := svc.ReviewStep(task.ID, ReviewInput{
		StepCode: rules.StepLegal, Conclusion: domain.ConclusionSuspend, Comment: "缺意见书",
	}, "李四"); err != nil {
		t.Fatal(err)
	}
	task, _ = svc.RequestSupplement(task.ID, "李四", "补法务材料")
	if task.Status != domain.TaskSupplementing {
		t.Fatalf("期望待补件状态，实际 %s", task.Status)
	}

	// 未补齐阻断材料不能恢复
	if _, err := svc.ResumeSupplement(task.ID, "李四"); err == nil {
		t.Fatal("阻断材料未齐应拒绝恢复补件")
	}

	// 补齐后只重开依赖步骤
	task, _ = svc.SubmitMaterials(task.ID, []string{rules.MatLegalOpinion, rules.MatBoardApproval}, "李四", "y.pdf")
	task, err = svc.ResumeSupplement(task.ID, "李四")
	if err != nil {
		t.Fatal(err)
	}
	statusOf := func(code string) string {
		for _, s := range task.Steps {
			if s.Code == code {
				return s.Status
			}
		}
		return ""
	}
	if statusOf(rules.StepLegal) != domain.StepReopened {
		t.Fatalf("法务步骤应被重开，实际 %s", statusOf(rules.StepLegal))
	}
	if statusOf(rules.StepFinance) != domain.StepPassed || statusOf(rules.StepRisk) != domain.StepPassed {
		t.Fatal("非依赖步骤的已通过结论必须保留")
	}
}

// 取消后暂存记录带任务身份，可续作
func TestCancelKeepsIdentityAndResume(t *testing.T) {
	svc := newTestService(t)
	_, task, _ := svc.CreateContract(bigSalesInput(), "张三")
	originalID := task.ID
	svc.Start(task.ID, "张三")
	task, _ = svc.CancelTask(task.ID, "张三", "临时取消")
	if task.Status != domain.TaskCancelled || task.ReadOnly {
		t.Fatal("取消后应为 cancelled 且仍可写（可续作）")
	}
	task, err := svc.ResumeTask(task.ID, "张三")
	if err != nil {
		t.Fatal(err)
	}
	if task.ID != originalID || task.Status != domain.TaskInReview {
		t.Fatalf("续作必须保持任务身份 %s 并恢复审查中状态", originalID)
	}
}

// 终止后全部只读可查，重新受理建立新版本
func TestTerminateReadOnlyAndReacceptNewVersion(t *testing.T) {
	svc := newTestService(t)
	contract, task, _ := svc.CreateContract(bigSalesInput(), "张三")
	task, _ = svc.Terminate(task.ID, "张三", "不再受理")
	if !task.ReadOnly || task.Status != domain.TaskTerminated {
		t.Fatal("终止后必须只读")
	}
	if _, err := svc.Start(task.ID, "张三"); err != ErrReadOnly {
		t.Fatalf("只读任务拒绝操作，期望 ErrReadOnly，实际 %v", err)
	}

	// 重新受理：主体改境外、金额变化 → 路径变化 → 人工结论需重新确认
	newTask, err := svc.Reaccept(contract.ID, ReacceptInput{
		Amount: 1_200_000, Counterparty: "Oversea Ltd", CounterpartyType: domain.PartyForeign,
	}, "王五")
	if err != nil {
		t.Fatal(err)
	}
	if newTask.Version != 2 || newTask.ID == task.ID {
		t.Fatal("重新受理必须产生新版本、新任务身份")
	}
	view, _ := svc.GetContract(contract.ID)
	if len(view.Tasks) != 2 || !view.Tasks[0].ReadOnly {
		t.Fatal("旧版本必须保留且仍为只读可查")
	}
}

// 路径变化时旧人工结论需重新确认
func TestPathChangeForcesReconfirm(t *testing.T) {
	svc := newTestService(t)
	in := CreateContractInput{
		Name: "服务合同", Type: domain.TypeService, Amount: 800_000,
		Counterparty: "云启科技", CounterpartyType: domain.PartyEnterprise,
	}
	contract, task, _ := svc.CreateContract(in, "张三")
	svc.SubmitMaterials(task.ID, []string{
		rules.MatContractDraft, rules.MatBusinessLic, rules.MatAuthDoc, rules.MatBudgetProof,
	}, "张三", "a.pdf")
	svc.Start(task.ID, "张三")
	for _, code := range []string{rules.StepIntake, rules.StepQualify, rules.StepFinance, rules.StepArchive} {
		svc.ReviewStep(task.ID, ReviewInput{StepCode: code, Conclusion: domain.ConclusionPass}, "张三")
	}
	done, _ := svc.GetTask(task.ID)
	if done.Status != domain.TaskApproved {
		t.Fatalf("应审查通过，实际 %s", done.Status)
	}

	newTask, err := svc.Reaccept(contract.ID, ReacceptInput{
		Amount: 1_200_000, CounterpartyType: domain.PartyForeign, Counterparty: "Oversea Tech",
	}, "王五")
	if err != nil {
		t.Fatal(err)
	}
	reconfirmCount := 0
	for _, step := range newTask.Steps {
		if step.PathChanged {
			reconfirmCount++
			if step.Status != domain.StepOpen {
				t.Fatalf("步骤 %s 应处于待重新确认（open）", step.Code)
			}
		}
	}
	if reconfirmCount == 0 {
		t.Fatal("路径变化后至少一个旧人工步骤应被标记重新确认")
	}
}

// 重复同类动作仅入历史，当前操作保持可继续
func TestDuplicateActionsRecordOnly(t *testing.T) {
	svc := newTestService(t)
	_, task, _ := svc.CreateContract(bigSalesInput(), "张三")
	svc.Start(task.ID, "张三")
	again, err := svc.Start(task.ID, "张三")
	if err != nil {
		t.Fatal(err)
	}
	if again.Status != domain.TaskInReview {
		t.Fatal("重复启动不应改变状态")
	}
	last := again.History[len(again.History)-1]
	if !last.Duplicate || last.Action != "start_duplicate" {
		t.Fatal("重复动作必须以 duplicate 标记写入历史")
	}
	// 当前操作仍可继续：审查不受影响
	svc.SubmitMaterials(task.ID, []string{rules.MatContractDraft}, "张三", "c.pdf")
	running, _ := svc.GetTask(task.ID)
	if running.ReadOnly {
		t.Fatal("重复动作后任务必须保持可继续")
	}
}

// 退回后重新进入，结论保留
func TestReturnAndReenter(t *testing.T) {
	svc := newTestService(t)
	_, task, _ := svc.CreateContract(bigSalesInput(), "张三")
	svc.Start(task.ID, "张三")
	svc.ReviewStep(task.ID, ReviewInput{StepCode: rules.StepIntake, Conclusion: domain.ConclusionPass}, "张三")
	task, _ = svc.ReturnTask(task.ID, "李四", "条款修改")
	if task.Status != domain.TaskReturned {
		t.Fatal("退回状态错误")
	}
	task, err := svc.ReenterTask(task.ID, "张三", "已修改")
	if err != nil || task.Status != domain.TaskInReview {
		t.Fatalf("重新进入失败: %v 状态 %s", err, task.Status)
	}
	for _, s := range task.Steps {
		if s.Code == rules.StepIntake && s.Status != domain.StepPassed {
			t.Fatal("退回重入后已完成结论应保留")
		}
	}
}
