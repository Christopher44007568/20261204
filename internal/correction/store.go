package correction

import (
	"sync"
	"time"
)

// Store is the in-memory application state. Every exported method takes the
// mutex so two entry points writing concurrently never corrupt state and the
// older record is preserved read-only rather than overwritten.
type Store struct {
	mu          sync.Mutex
	editions    map[string]Edition
	paragraphs  map[string]Paragraph
	channels    map[string]Channel
	corrections map[string]Correction
	conflicts   map[string]Conflict
	releases    []ReleasePackage
	drafts      map[string]Draft
	checkpoints map[string]*Checkpoint
	log         []OperationLog
	counter     int
}

// NewStore builds a store seeded with bounded, deterministic reference data.
func NewStore() *Store {
	base := time.Date(2026, 1, 15, 9, 0, 0, 0, time.UTC)
	s := &Store{
		editions:    map[string]Edition{},
		paragraphs:  map[string]Paragraph{},
		channels:    map[string]Channel{},
		corrections: map[string]Correction{},
		conflicts:   map[string]Conflict{},
		drafts:      map[string]Draft{},
		checkpoints: map[string]*Checkpoint{},
	}

	s.editions["ed-1"] = Edition{ID: "ed-1", Title: "年度技术报告", Version: "2026.1", Published: "2026-01-10"}
	s.editions["ed-2"] = Edition{ID: "ed-2", Title: "年度技术报告", Version: "2026.2", Published: "2026-06-01"}

	s.paragraphs["p-1"] = Paragraph{ID: "p-1", EditionID: "ed-1", Sequence: 1, Text: "系统在峰值时每秒处理一万个请求。"}
	s.paragraphs["p-2"] = Paragraph{ID: "p-2", EditionID: "ed-1", Sequence: 2, Text: "该结论由工程团队在第三季度验证。"}
	s.paragraphs["p-3"] = Paragraph{ID: "p-3", EditionID: "ed-2", Sequence: 1, Text: "新版本将延迟降低到了八十毫秒。"}

	s.channels["ch-web"] = Channel{ID: "ch-web", Name: "官网"}
	s.channels["ch-pdf"] = Channel{ID: "ch-pdf", Name: "PDF 下载"}
	s.channels["ch-feed"] = Channel{ID: "ch-feed", Name: "订阅推送"}

	// One already-published correction proves that history is never
	// overwritten: correcting it again requires a brand-new correction.
	published := Correction{
		ID:           "c-published-1",
		EditionID:    "ed-1",
		ParagraphID:  "p-1",
		ChannelIDs:   []string{"ch-web"},
		ErrorType:    ErrorFactual,
		OriginalText: "一万个请求",
		CorrectText:  "十万个请求",
		Plan:         "随官网下一次例行更新发布。",
		Status:       StatusPublished,
		Revision:     1,
		CreatedAt:    base,
		UpdatedAt:    base,
		History: []HistoryEntry{{
			At: base, Action: "publish", Detail: "随发布包 rel-1 发布",
			Revision: 1,
		}},
	}
	s.corrections[published.ID] = published
	s.releases = append(s.releases, ReleasePackage{
		ID:          "rel-1",
		ChannelID:   "ch-web",
		GeneratedAt: base.Add(time.Hour),
		Items: []ReleaseItem{{
			CorrectionID: "c-published-1",
			EditionID:    "ed-1",
			ParagraphID:  "p-1",
			ErrorType:    ErrorFactual,
			CorrectText:  "十万个请求",
			Plan:         "随官网下一次例行更新发布。",
			Revision:     1,
		}},
	})
	return s
}

func (s *Store) nextID(prefix string) string {
	s.counter++
	seq := s.counter
	return prefix + "-" + itoa(seq)
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var buf [20]byte
	i := len(buf)
	for n > 0 {
		i--
		buf[i] = byte('0' + n%10)
		n /= 10
	}
	return string(buf[i:])
}

func (s *Store) appendLog(entry, action, targetID, detail string) {
	s.log = append(s.log, OperationLog{
		Seq:      len(s.log) + 1,
		At:       time.Now().UTC(),
		Entry:    entry,
		Action:   action,
		TargetID: targetID,
		Detail:   detail,
	})
}
