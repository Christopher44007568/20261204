package plan

import "testing"

func newValidPlan() *Plan {
	return &Plan{
		ReleaseType:       ReleaseStandard,
		Version:           "1.2.0",
		DataCompatibility: "向后兼容 v1 数据",
		Roles:             []string{"发布负责人", "值班运维"},
		CommunicationList: []string{"#release-channel"},
		TriggerConditions: []TriggerCondition{
			{ID: "tc1", Version: "1.2.0", Condition: "错误率 > 5%"},
		},
		VerificationSteps: []VerificationStep{
			{ID: "vs1", Version: "1.2.0", Action: "检查核心接口可用"},
		},
		Steps: TemplateFor(ReleaseStandard),
	}
}

func hasCode(issues []Issue, code string) bool {
	for _, i := range issues {
		if i.Code == code {
			return true
		}
	}
	return false
}

func TestValidateOK(t *testing.T) {
	if issues := Validate(newValidPlan()); HasBlocking(issues) {
		t.Fatalf("有效预案不应有阻止性问题: %+v", issues)
	}
}

func TestDeleteCriticalStepBlocksSubmit(t *testing.T) {
	p := newValidPlan()
	p.Steps = p.Steps[1:] // 删除关键步骤 stop-traffic
	issues := Validate(p)
	if !hasCode(issues, "critical_step_missing") {
		t.Fatal("删除关键步骤必须阻止提交")
	}
}

func TestTriggerVerificationVersionMismatch(t *testing.T) {
	p := newValidPlan()
	p.VerificationSteps[0].Version = "9.9.9"
	if issues := Validate(p); !hasCode(issues, "version_mismatch") {
		t.Fatal("触发条件与验证步骤版本不一致必须报错")
	}
}

func TestMutuallyExclusiveDataVersions(t *testing.T) {
	p := newValidPlan()
	p.Steps[0].DataVersion = "v-schema-prev"
	p.Steps[1].DataVersion = "v-schema-next"
	issues := Validate(p)
	if !hasCode(issues, "data_version_conflict") {
		t.Fatal("互斥数据版本必须标记冲突")
	}
	for _, i := range issues {
		if i.Code == "data_version_conflict" && i.Blocking {
			t.Fatal("数据版本冲突为标记而非阻止")
		}
	}
}

func TestAdjustTemplatePreservesAndFlagsNew(t *testing.T) {
	p := newValidPlan()
	p.Steps[0].DataVersion = "custom-kept"
	AdjustTemplate(p, ReleaseMajor)
	if stepByID(p.Steps, "stop-traffic").DataVersion != "custom-kept" {
		t.Fatal("切换版本类型后仍适用内容必须保留")
	}
	db := stepByID(p.Steps, "rollback-db")
	if db == nil || !db.MustReview {
		t.Fatal("新增模板步骤必须标记为待查看")
	}
	if issues := Validate(p); !hasCode(issues, "step_unreviewed") {
		t.Fatal("未查看的新增步骤必须阻止提交")
	}
}
