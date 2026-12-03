package contract

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// Store 是内存版合同存储，模拟按业务键持久化的合同记录与检查点。
// 所有读取都返回深拷贝，调用方修改不会污染存储；过滤动作不改动底层数据。
type Store struct {
	mu          sync.RWMutex
	records     map[string]*ContractRecord
	checkpoints map[string]map[string]*Checkpoint
	now         func() time.Time
}

// NewStore 创建带模拟数据的合同存储。
func NewStore() *Store {
	store := &Store{
		records:     map[string]*ContractRecord{},
		checkpoints: map[string]map[string]*Checkpoint{},
		now:         time.Now,
	}
	store.seed()
	return store
}

func (s *Store) seed() {
	lines := []ContractLine{
		{ID: "L1", Title: "服务器采购合同正文", Category: "goods", Amount: 1200000, Status: StatusSynced},
		{ID: "L2", Title: "三年维保补充协议", Category: "service", Amount: 360000, Status: StatusPendingReview},
		{ID: "L3", Title: "机房改造条款", Category: "works", Amount: 800000, Status: StatusDraft},
		{ID: "L4", Title: "争议解决条款修订", Category: "service", Amount: 0, Status: StatusRejected},
	}
	for i := range lines {
		decorate(&lines[i], "2026-11-20T10:00:00Z")
	}
	record := &ContractRecord{
		BusinessKey: "PO-2026-0001",
		Supplier:    "华东数字设备有限公司",
		Title:       "数据中心扩容采购",
		Status:      StatusPendingReview,
		StatusLabel: StatusLabel(StatusPendingReview),
		Lines:       lines,
	}
	record.Stats = computeStats(record.Lines)
	s.records[record.BusinessKey] = record

	cp := &Checkpoint{
		ID:          "CP-2026-10-01",
		BusinessKey: record.BusinessKey,
		Note:        "合同初稿检查点",
		CreatedAt:   "2026-10-01T09:00:00Z",
		Snapshot: []ContractLine{
			newLine("L1", "服务器采购合同正文", "goods", 1100000, StatusSynced, "2026-10-01T09:00:00Z"),
			newLine("L2", "维保框架协议", "service", 300000, StatusDraft, "2026-10-01T09:00:00Z"),
			newLine("L3", "机房土建预留条款", "works", 600000, StatusRejected, "2026-10-01T09:00:00Z"),
		},
	}
	s.checkpoints[record.BusinessKey] = map[string]*Checkpoint{cp.ID: cp}
}

func newLine(id, title, category string, amount float64, status, updatedAt string) ContractLine {
	line := ContractLine{ID: id, Title: title, Category: category, Amount: amount, Status: status, UpdatedAt: updatedAt}
	decorate(&line, updatedAt)
	return line
}

func decorate(line *ContractLine, updatedAt string) {
	line.StatusLabel = StatusLabel(line.Status)
	line.Synced = IsSynced(line.Status)
	line.UpdatedAt = updatedAt
}

func computeStats(lines []ContractLine) SyncStats {
	stats := SyncStats{Total: len(lines)}
	for _, line := range lines {
		switch line.Status {
		case StatusSynced:
			stats.Synced++
		case StatusPendingReview:
			stats.PendingReview++
		case StatusDraft:
			stats.Draft++
		case StatusRejected:
			stats.Rejected++
		}
	}
	return stats
}

func cloneLine(line ContractLine) ContractLine {
	copyLine := line
	return copyLine
}

func cloneLines(lines []ContractLine) []ContractLine {
	out := make([]ContractLine, len(lines))
	for i, line := range lines {
		out[i] = cloneLine(line)
	}
	return out
}

func cloneRecord(record *ContractRecord) ContractRecord {
	out := *record
	out.Lines = cloneLines(record.Lines)
	return out
}

// ListBusinessKeys 返回当前模拟存储中的全部业务键。
func (s *Store) ListBusinessKeys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	keys := make([]string, 0, len(s.records))
	for key := range s.records {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	return keys
}

// GetRecord 按业务键返回模拟记录；不存在时返回错误。
func (s *Store) GetRecord(businessKey string) (ContractRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	record, ok := s.records[businessKey]
	if !ok {
		return ContractRecord{}, fmt.Errorf("业务键 %s 不存在", businessKey)
	}
	return cloneRecord(record), nil
}
