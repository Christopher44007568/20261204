package plan

import "fmt"

// Validate 在多处步骤间做一致性检查，返回全部问题。
// 含 Blocking 问题时提交必须被阻止。
func Validate(p *Plan) []Issue {
	var issues []Issue

	// 1. 关键回滚步骤缺失则阻止提交。
	present := map[string]bool{}
	for _, s := range p.Steps {
		present[s.ID] = true
	}
	for id := range criticalIDs(p.ReleaseType) {
		if !present[id] {
			issues = append(issues, Issue{
				Code: "critical_step_missing", Blocking: true, StepID: id,
				Message: fmt.Sprintf("关键回滚步骤 %s 已被删除，阻止提交", id),
			})
		}
	}

	// 2. 触发条件与验证步骤必须对应同一版本。
	triggerVersions := map[string]bool{}
	for _, tc := range p.TriggerConditions {
		triggerVersions[tc.Version] = true
	}
	for _, vs := range p.VerificationSteps {
		if !triggerVersions[vs.Version] {
			issues = append(issues, Issue{
				Code: "version_mismatch", Blocking: true, StepID: vs.ID,
				Message: fmt.Sprintf("验证步骤 %s 的版本 %s 与触发条件版本不一致", vs.ID, vs.Version),
			})
		}
	}

	// 3. 不同步骤使用互斥数据版本时标记冲突。
	seen := map[string]string{} // 互斥组 -> 已用数据版本
	for _, s := range p.Steps {
		group, ok := mutuallyExclusive[s.DataVersion]
		if !ok {
			continue
		}
		if prev, clash := seen[group]; clash && prev != s.DataVersion {
			issues = append(issues, Issue{
				Code: "data_version_conflict", Blocking: false, StepID: s.ID,
				Message: fmt.Sprintf("步骤 %s 的数据版本与先前步骤冲突：%s", s.ID, describeVersions(prev, s.DataVersion)),
			})
		} else {
			seen[group] = s.DataVersion
		}
	}

	// 4. 新增步骤必须查看后才可提交。
	for _, s := range p.Steps {
		if s.MustReview && !s.Reviewed {
			issues = append(issues, Issue{
				Code: "step_unreviewed", Blocking: true, StepID: s.ID,
				Message: fmt.Sprintf("新增步骤 %s 尚未查看确认", s.Name),
			})
		}
	}

	// 5. 必填字段检查。
	if p.DataCompatibility == "" || len(p.Roles) == 0 || len(p.CommunicationList) == 0 {
		issues = append(issues, Issue{
			Code: "missing_fields", Blocking: true,
			Message: "数据兼容、执行角色、沟通清单为必填项",
		})
	}

	return issues
}

// HasBlocking 判断是否存在阻止提交的问题。
func HasBlocking(issues []Issue) bool {
	for _, i := range issues {
		if i.Blocking {
			return true
		}
	}
	return false
}
