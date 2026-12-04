package plan

import "fmt"

// templateSteps 各版本类型的模板步骤，Critical 步骤不可删除。
var templateSteps = map[ReleaseType][]Step{
	ReleaseStandard: {
		{ID: "stop-traffic", Name: "停止新版本流量", Critical: true, DataVersion: "v-current"},
		{ID: "restore-app", Name: "恢复应用至上一版本", Critical: true, DataVersion: "v-current"},
		{ID: "verify-health", Name: "健康检查验证", Critical: false, DataVersion: "v-current"},
	},
	ReleaseHotfix: {
		{ID: "stop-traffic", Name: "停止新版本流量", Critical: true, DataVersion: "v-current"},
		{ID: "revert-hotfix", Name: "回退热修补丁", Critical: true, DataVersion: "v-current"},
		{ID: "verify-health", Name: "健康检查验证", Critical: false, DataVersion: "v-current"},
	},
	ReleaseMajor: {
		{ID: "stop-traffic", Name: "停止新版本流量", Critical: true, DataVersion: "v-current"},
		{ID: "restore-app", Name: "恢复应用至上一版本", Critical: true, DataVersion: "v-current"},
		{ID: "rollback-db", Name: "数据库结构回滚", Critical: true, DataVersion: "v-schema-prev"},
		{ID: "verify-health", Name: "健康检查验证", Critical: false, DataVersion: "v-current"},
		{ID: "notify-stakeholders", Name: "通知干系人", Critical: false, DataVersion: "v-current"},
	},
}

// mutuallyExclusive 互斥数据版本组：同组不同版本不能同时被不同步骤使用。
var mutuallyExclusive = map[string]string{
	"v-schema-prev": "schema-target",
	"v-schema-next": "schema-target",
}

// TemplateFor 返回指定版本类型的模板步骤深拷贝。
func TemplateFor(rt ReleaseType) []Step {
	src, ok := templateSteps[rt]
	if !ok {
		src = templateSteps[ReleaseStandard]
	}
	out := make([]Step, len(src))
	copy(out, src)
	return out
}

// AdjustTemplate 切换版本类型后自动调整步骤：
// 保留仍适用（同 ID）的步骤内容，新增模板步骤标记 MustReview。
func AdjustTemplate(p *Plan, newType ReleaseType) {
	existing := map[string]Step{}
	for _, s := range p.Steps {
		existing[s.ID] = s
	}
	merged := make([]Step, 0)
	for _, tpl := range TemplateFor(newType) {
		if old, ok := existing[tpl.ID]; ok {
			merged = append(merged, old) // 保留仍适用内容
			continue
		}
		tpl.MustReview = true // 新增步骤必须查看
		merged = append(merged, tpl)
	}
	p.Steps = merged
	p.ReleaseType = newType
}

// criticalIDs 返回版本类型要求的关键步骤 ID 集合。
func criticalIDs(rt ReleaseType) map[string]bool {
	ids := map[string]bool{}
	for _, s := range TemplateFor(rt) {
		if s.Critical {
			ids[s.ID] = true
		}
	}
	return ids
}

func stepByID(steps []Step, id string) *Step {
	for i := range steps {
		if steps[i].ID == id {
			return &steps[i]
		}
	}
	return nil
}

func describeVersions(a, b string) string {
	return fmt.Sprintf("%s 与 %s", a, b)
}
