package plan

import "testing"

func TestRunFailureLocksPreviousSteps(t *testing.T) {
	p := newValidPlan()
	e := &Engine{}
	steps := e.Run(p, "restore-app", "type=standard")
	if steps == nil {
		t.Fatal("有效预案应可执行")
	}
	if !p.Steps[0].ReadOnly || p.Steps[0].Status != StepSucceeded {
		t.Fatal("失败后此前结果必须转为只读记录")
	}
	if p.Steps[1].Status != StepFailed {
		t.Fatal("failAt 步骤应标记失败")
	}
	// 操作日志应能还原输入版本与出错位置。
	var failLog *LogEntry
	for i := range e.Logs {
		if e.Logs[i].Action == "step_failed" {
			failLog = &e.Logs[i]
		}
	}
	if failLog == nil || failLog.Version != "1.2.0" || failLog.StepID != "restore-app" {
		t.Fatal("日志必须记录输入版本与出错位置")
	}
}

func TestConfirmedDecisionCannotBeOverturned(t *testing.T) {
	p := newValidPlan()
	e := &Engine{}
	e.Run(p, "restore-app", "")

	next := *p
	nextSteps := make([]Step, len(p.Steps))
	copy(nextSteps, p.Steps)
	next.Steps = nextSteps
	next.Steps[0].Status = StepPending // 试图推翻已确认结果
	if err := e.ApplyUpdate(p, &next, ""); err == nil {
		t.Fatal("失败后不得推翻已确认决定")
	}
}

func TestRunRejectedWhenBlockingIssues(t *testing.T) {
	p := newValidPlan()
	p.Steps = p.Steps[1:]
	e := &Engine{}
	if steps := e.Run(p, "", ""); steps != nil {
		t.Fatal("存在阻止性问题时不得执行回滚")
	}
}

func TestEmptyResultSampleRetryable(t *testing.T) {
	s := EmptyResultSample("1.2.0")
	if s["retry"] != true || s["version"] != "1.2.0" {
		t.Fatal("空结果样例必须可重试并携带版本")
	}
}
