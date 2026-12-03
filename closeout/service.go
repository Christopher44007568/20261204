package closeout

import (
	"fmt"
	"sync"
	"time"
)

// Clock 抽象时间来源，便于模拟器与测试确定化。
type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now() }

// Service 是事件关闭核查的内存领域服务。
type Service struct {
	mu        sync.Mutex
	clock     Clock
	incidents map[string]*Incident
	incSeq    int
	gateSeq   int
	evSeq     int
}

func NewService() *Service {
	return &Service{clock: SystemClock{}, incidents: map[string]*Incident{}}
}

func NewServiceWithClock(clock Clock) *Service {
	return &Service{clock: clock, incidents: map[string]*Incident{}}
}

// CreateIncident 建立事件及其第 1 个处理版本，状态为待复核。
func (s *Service) CreateIncident(id, title string) (*Incident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if id == "" {
		s.incSeq++
		id = fmt.Sprintf("INC-%03d", s.incSeq)
	}
	if _, exists := s.incidents[id]; exists {
		return nil, fmt.Errorf("事件 %s 已存在", id)
	}
	now := s.clock.Now()
	inc := &Incident{
		ID: id, Title: title, Status: StatusPendingReview,
		CurrentVersion: 1, Versions: map[int]*Version{},
		CreatedAt: now,
	}
	gates := DefaultChecklist()
	for _, items := range gates {
		for _, item := range items {
			item.Proven = false
			item.EvidenceID = ""
		}
	}
	inc.Versions[1] = s.newVersion(gates, map[string]*Evidence{}, now)
	s.incidents[id] = inc
	return s.cloneIncident(inc), nil
}

// DeleteSource 删除源对象：事件标记为只读历史，已封存版本仍可回看，
// 当前未关闭版本的核查操作仍可继续（写入由具体方法按规则放行）。
func (s *Service) DeleteSource(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, err := s.requireIncident(id)
	if err != nil {
		return err
	}
	inc.SourceDeleted = true
	return nil
}

// Reopen 重新打开已关闭事件：封存旧版本并生成新的处理版本，
// 旧关闭记录与证据快照保持不变、随时可回看。
func (s *Service) Reopen(id, reason string) (*Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	if inc.SourceDeleted {
		return nil, fmt.Errorf("%w：%s", ErrSourceDeleted, id)
	}
	if inc.Status != StatusClosed {
		return nil, ErrNotClosed
	}
	old := inc.Versions[inc.CurrentVersion]
	if !old.Sealed {
		return nil, fmt.Errorf("内部状态异常：已关闭事件的版本 %d 未封存", old.Version)
	}

	now := s.clock.Now()
	next := inc.CurrentVersion + 1
	// 新版本继承在档证据与门槛进度，不复制已删除证据（其只存在于旧快照）。
	liveEvidence := map[string]*Evidence{}
	for evID, ev := range old.Evidence {
		if !ev.Deleted {
			liveEvidence[evID] = cloneEvidence(ev)
		}
	}
	nv := s.newVersion(cloneGates(old.Gates), liveEvidence, now)
	nv.Version = next
	for _, items := range nv.Gates {
		for _, item := range items {
			item.Proven = s.evaluateItem(item, nv.Evidence)
		}
	}
	inc.Versions[next] = nv
	inc.CurrentVersion = next
	inc.Status = StatusPendingReview
	return s.cloneVersion(nv), nil
}

// ListVersions 返回全部版本号（升序）。
func (s *Service) ListVersions(id string) ([]int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	versions := make([]int, 0, len(inc.Versions))
	for v := range inc.Versions {
		versions = append(versions, v)
	}
	for i := 0; i < len(versions); i++ {
		for j := i + 1; j < len(versions); j++ {
			if versions[j] < versions[i] {
				versions[i], versions[j] = versions[j], versions[i]
			}
		}
	}
	return versions, nil
}

// ViewVersion 回看任意处理版本（含已封存旧版本）的只读深拷贝。
func (s *Service) ViewVersion(id string, version int) (*Version, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	v, ok := inc.Versions[version]
	if !ok {
		return nil, fmt.Errorf("版本 %d 不存在", version)
	}
	return s.cloneVersion(v), nil
}

// GetIncident 返回事件的只读深拷贝。
func (s *Service) GetIncident(id string) (*Incident, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inc, err := s.requireIncident(id)
	if err != nil {
		return nil, err
	}
	return s.cloneIncident(inc), nil
}

func (s *Service) requireIncident(id string) (*Incident, error) {
	inc, ok := s.incidents[id]
	if !ok {
		return nil, fmt.Errorf("%w：%s", ErrIncidentNotFound, id)
	}
	return inc, nil
}

func (s *Service) currentWorkingVersion(inc *Incident) (*Version, error) {
	v := inc.Versions[inc.CurrentVersion]
	if v.Sealed {
		return nil, ErrVersionSealed
	}
	return v, nil
}

func (s *Service) newVersion(gates map[Stage][]*GateItem, evidence map[string]*Evidence, now time.Time) *Version {
	for _, items := range gates {
		for _, item := range items {
			if item.ID == "" {
				s.gateSeq++
				item.ID = fmt.Sprintf("G%03d", s.gateSeq)
			}
		}
	}
	return &Version{
		Version: 1, OpenedAt: now,
		Gates: gates, Evidence: evidence,
	}
}
