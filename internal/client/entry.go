package client

import (
	"fmt"
	"sort"
	"sync"
	"time"
)

// ResponseState 是入口上一次确认的计划状态。
type ResponseState struct {
	PlanID  string `json:"planId"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Seq     int64  `json:"seq"`
	At      string `json:"at"`
}

// HistoryRecord 记录每次到达入口的响应，包括被判定为过期而丢弃的迟到响应。
type HistoryRecord struct {
	Seq     int64  `json:"seq"`
	PlanID  string `json:"planId"`
	Status  string `json:"status"`
	Version int    `json:"version"`
	Applied bool   `json:"applied"`
	Reason  string `json:"reason,omitempty"`
	At      string `json:"at"`
}

// Entry 表示一个处理入口（例如不同页面/菜单打开的整改计划视图）。
type Entry struct {
	ID      string
	mu      sync.Mutex
	seq     int64
	current *ResponseState
	history []HistoryRecord
}

// EntryStore 管理多个并行入口。
type EntryStore struct {
	mu      sync.Mutex
	entries map[string]*Entry
}

// NewEntryStore 创建入口存储。
func NewEntryStore() *EntryStore {
	return &EntryStore{entries: map[string]*Entry{}}
}

// Entry 获取或创建入口。
func (s *EntryStore) Entry(id string) *Entry {
	s.mu.Lock()
	defer s.mu.Unlock()
	entry, ok := s.entries[id]
	if !ok {
		entry = &Entry{ID: id}
		s.entries[id] = entry
	}
	return entry
}

// terminalStatuses 是一旦确认就不允许被迟到响应覆盖的终端状态。
var terminalStatuses = map[string]bool{
	"done":   true,
	"closed": true,
}

// ApplyResponse 应用到达入口的计划响应。
// 规则：
//  1. 每个响应先进入历史（无论是否采用）。
//  2. 已确认终端态（done/closed）后，迟到响应一律不得覆盖，只记录为 stale。
//  3. 非终端态下按版本号与单调序号比较，旧响应转入历史，不覆盖较新状态。
func (e *Entry) ApplyResponse(planID, status string, version int) (ResponseState, HistoryRecord, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.seq++
	record := HistoryRecord{
		Seq:     e.seq,
		PlanID:  planID,
		Status:  status,
		Version: version,
		At:      time.Now().UTC().Format(time.RFC3339Nano),
	}
	if e.current != nil && e.current.PlanID != planID {
		record.Reason = "plan_id_mismatch"
		e.history = append(e.history, record)
		return *e.current, record, fmt.Errorf("client entry %s: response belongs to plan %s, current is %s",
			e.ID, planID, e.current.PlanID)
	}
	if e.current != nil && terminalStatuses[e.current.Status] {
		record.Reason = "terminal_state_guard"
		e.history = append(e.history, record)
		return *e.current, record, fmt.Errorf("client entry %s: stale response (status=%s version=%d) rejected, confirmed %s is terminal",
			e.ID, status, version, e.current.Status)
	}
	if e.current != nil && version < e.current.Version {
		record.Reason = "stale_version"
		e.history = append(e.history, record)
		return *e.current, record, fmt.Errorf("client entry %s: stale response version %d older than confirmed %d",
			e.ID, version, e.current.Version)
	}
	state := &ResponseState{
		PlanID:  planID,
		Status:  status,
		Version: version,
		Seq:     e.seq,
		At:      record.At,
	}
	e.current = state
	record.Applied = true
	e.history = append(e.history, record)
	return *state, record, nil
}

// Current 返回入口当前确认状态。
func (e *Entry) Current() (ResponseState, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if e.current == nil {
		return ResponseState{}, false
	}
	return *e.current, true
}

// History 返回入口的完整响应历史（含迟到/被丢弃响应）。
func (e *Entry) History() []HistoryRecord {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]HistoryRecord(nil), e.history...)
}

// SnapshotEntries 返回全部入口的当前状态，按入口 ID 排序。
func (s *EntryStore) SnapshotEntries() map[string]ResponseState {
	s.mu.Lock()
	ids := make([]string, 0, len(s.entries))
	for id := range s.entries {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	s.mu.Unlock()

	out := map[string]ResponseState{}
	for _, id := range ids {
		if state, ok := s.Entry(id).Current(); ok {
			out[id] = state
		}
	}
	return out
}
