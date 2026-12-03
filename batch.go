package research

import "time"

type BatchRecord struct {
	ID            string            `json:"id"`
	BusinessKey   string            `json:"businessKey"`
	SourceID      string            `json:"sourceId"`
	SourceVersion string            `json:"sourceVersion"`
	Payload       map[string]any    `json:"payload"`
	Metadata      map[string]string `json:"metadata"`
	ReceivedAt    time.Time         `json:"receivedAt"`
	Expired       bool              `json:"expired"`
	Stale         bool              `json:"stale"`
	Final         bool              `json:"final"`
}

type BatchOutcome string

const (
	BatchApplied                   BatchOutcome = "applied"
	BatchConfirmed                 BatchOutcome = "confirmed"
	BatchArchivedExpired           BatchOutcome = "archived_expired"
	BatchArchivedAfterConfirmation BatchOutcome = "archived_after_confirmation"
	BatchSuperseded                BatchOutcome = "superseded"
)

type BatchRecordResult struct {
	RecordID    string       `json:"recordId"`
	BusinessKey string       `json:"businessKey"`
	Outcome     BatchOutcome `json:"outcome"`
	Applied     bool         `json:"applied"`
	Confirmed   bool         `json:"confirmed"`
	Reason      string       `json:"reason"`
}

type BatchState struct {
	BusinessKey   string        `json:"businessKey"`
	RecordID      string        `json:"recordId,omitempty"`
	SourceID      string        `json:"sourceId,omitempty"`
	SourceVersion string        `json:"sourceVersion,omitempty"`
	Confirmed     bool          `json:"confirmed"`
	AppliedAt     time.Time     `json:"appliedAt"`
	CurrentRecord *BatchRecord  `json:"currentRecord,omitempty"`
	Archived      []BatchRecord `json:"archived"`
}

type BatchResult struct {
	ProcessedAt time.Time           `json:"processedAt"`
	Records     []BatchRecordResult `json:"records"`
	States      []BatchState        `json:"states"`
}

type BatchRequest struct {
	Records []BatchRecord `json:"records"`
}
