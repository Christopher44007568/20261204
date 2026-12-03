package main

import (
	"countersign/internal/domain"
	"countersign/internal/store"
)

// seedIfEmpty 在首次启动时写入演示数据：
// 覆盖已解决、冲突、待补充、撤回后待处理四类典型场景。
func seedIfEmpty(st *store.Store) {
	if len(st.ListItems()) > 0 {
		return
	}
	reviewers := []string{"张伟（设计审查）", "李娜（合规审查）", "王强（安全审查）"}
	st.SetReviewers(reviewers)

	// 1. 一致同意 -> 已解决/通过。
	approved := st.CreateItem("DOC-001", "接口权限矩阵评审", "核对各角色的接口调用权限是否最小化。")
	for _, reviewer := range reviewers {
		if _, err := st.UpsertOpinion(approved.ID, reviewer, domain.DecisionApprove, "权限粒度符合最小权限原则。"); err != nil {
			panic(err)
		}
	}

	// 2. 同意 vs 不同意 -> 分歧，并列展示。
	conflict := st.CreateItem("DOC-002", "数据留存周期条款", "确认用户行为日志留存 24 个月的合规性。")
	_, _ = st.UpsertOpinion(conflict.ID, reviewers[0], domain.DecisionApprove, "留存周期满足风控分析需要。")
	_, _ = st.UpsertOpinion(conflict.ID, reviewers[1], domain.DecisionReject, "超出合规允许的最长留存期。")
	_, _ = st.UpsertOpinion(conflict.ID, reviewers[2], domain.DecisionApprove, "已做脱敏处理，可以接受。")

	// 3. 要求补充材料 -> 待补充。
	supp := st.CreateItem("DOC-003", "第三方组件清单核验", "SBOM 中缺少两个组件的许可证说明。")
	_, _ = st.UpsertOpinion(supp.ID, reviewers[0], domain.DecisionSupplement, "请补充许可证文本与版本号。")
	_, _ = st.UpsertOpinion(supp.ID, reviewers[1], domain.DecisionSupplement, "还需漏洞扫描报告。")

	// 4. 曾一致同意，张伟撤回 -> 通过状态不再维持，历史保留。
	withdrawn := st.CreateItem("DOC-004", "应急回滚预案演练", "验证生产故障时的回滚流程与耗时。")
	for _, reviewer := range reviewers {
		_, _ = st.UpsertOpinion(withdrawn.ID, reviewer, domain.DecisionApprove, "演练通过。")
	}
	_, _ = st.WithdrawOpinion(withdrawn.ID, reviewers[0], "发现新场景未覆盖，撤回同意待复核。")

	// 5. 已关闭的历史会签：关闭后原始意见仍完整保留且只读。
	closed := st.CreateItem("DOC-000", "上季度架构基线归档", "已完成归档的历史审查项。")
	_, _ = st.UpsertOpinion(closed.ID, reviewers[0], domain.DecisionApprove, "归档材料齐全。")
	_, _ = st.SetClosed(closed.ID, true, "系统管理员")
}
