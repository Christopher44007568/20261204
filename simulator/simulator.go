// Package simulator 用 Go 实现“事件关闭核查流程”的数据模拟器。
// 模拟器覆盖正常关闭路径，并为每条异常规则提供“异常路径备选”，
// 输出结构化报告供演示与验收核查。
package simulator

import (
	"errors"
	"fmt"
	"sync"
	"time"

	"incidentcloseout/closeout"
)

// SimPath 标识模拟器走的路径类型。
type SimPath string

const (
	PathNormalClose       SimPath = "正常路径-关闭成功"
	PathGateBlocked       SimPath = "异常路径-门槛未满足被阻断"
	PathKeyEvidenceDelete SimPath = "异常路径-关键证据删除导致关闭失效"
	PathNonKeyRejected    SimPath = "异常路径-非关键证据删除被拒绝"
	PathReopenVersion     SimPath = "异常路径-重新打开生成新处理版本"
	PathSnapshotImmutable SimPath = "异常路径-旧版本快照不可改写"
	PathSourceDeleted     SimPath = "异常路径-源对象删除后历史只读且当前可继续"
)

// SimOutcome 是单条路径的最终判定。
type SimOutcome string

const (
	OutcomeExpected   SimOutcome = "符合预期"
	OutcomeUnexpected SimOutcome = "不符合预期"
)

// SimStep 记录路径中的一次操作及其结果。
type SimStep struct {
	Action string
	OK     bool
	Detail string
}

// SimulationReport 是一条模拟路径的完整报告。
type SimulationReport struct {
	IncidentID string
	Path       SimPath
	Outcome    SimOutcome
	Steps      []SimStep
	Assertions []string
}

// FakeClock 提供确定性的递增时间，便于回放与测试。
type FakeClock struct {
	mu   sync.Mutex
	base time.Time
	sec  int64
}

func NewFakeClock() *FakeClock {
	return &FakeClock{base: time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)}
}

func (c *FakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.sec++
	return c.base.Add(time.Duration(c.sec) * time.Second)
}

// Simulator 在隔离的事件上逐条回放正常/异常路径。
type Simulator struct {
	svc *closeout.Service
}

func New() *Simulator {
	return &Simulator{svc: closeout.NewServiceWithClock(NewFakeClock())}
}

func (r *SimulationReport) step(action string, ok bool, detail string) {
	r.Steps = append(r.Steps, SimStep{Action: action, OK: ok, Detail: detail})
}

func (r *SimulationReport) passWhen(cond bool, assertion string) {
	if cond {
		r.Assertions = append(r.Assertions, "✔ "+assertion)
	} else {
		r.Assertions = append(r.Assertions, "✘ "+assertion)
		r.Outcome = OutcomeUnexpected
	}
}

func errText(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

func isGateBlocked(err error) bool {
	var blocked *closeout.GateBlockedError
	return errors.As(err, &blocked)
}

// RunAll 运行全部正常路径与异常路径备选并返回报告。
func (m *Simulator) RunAll() []SimulationReport {
	reports := []SimulationReport{
		m.runNormalClose(),
		m.runGateBlocked(),
		m.runKeyEvidenceDelete(),
		m.runNonKeyRejected(),
		m.runReopenVersion(),
		m.runSnapshotImmutable(),
		m.runSourceDeleted(),
	}
	return reports
}

// gateIDs 按阶段顺序收集门槛项 ID。
func gateIDs(inc *closeout.Incident) []string {
	ids := make([]string, 0)
	v := inc.Versions[inc.CurrentVersion]
	for _, stage := range closeout.Stages() {
		for _, item := range v.Gates[stage] {
			ids = append(ids, item.ID)
		}
	}
	return ids
}

// satisfyAllGates 为全部 8 个门槛项逐项补证。
func (m *Simulator) satisfyAllGates(id string, gates []string) []SimStep {
	steps := make([]SimStep, 0, len(gates))
	for i, gid := range gates {
		_, err := m.svc.SubmitEvidence(id, gid,
			fmt.Sprintf("证据-%d", i+1), "模拟核查证据内容")
		steps = append(steps, SimStep{
			Action: "补证 " + gid, OK: err == nil, Detail: errText(err),
		})
	}
	return steps
}
