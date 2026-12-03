package research

import "time"

type Report struct {
	StudyID     string             `json:"studyId"`
	BusinessKey string             `json:"businessKey"`
	GeneratedAt time.Time          `json:"generatedAt"`
	Conclusions []ReportConclusion `json:"conclusions"`
}

type ReportConclusion struct {
	ID          string            `json:"id"`
	Text        string            `json:"text"`
	Status      ConclusionStatus  `json:"status"`
	ConfirmedAt *time.Time        `json:"confirmedAt,omitempty"`
	ConfirmedBy string            `json:"confirmedBy,omitempty"`
	Evidence    []ReportEvidence  `json:"evidence"`
	SourceChain []SourceChainLink `json:"sourceChain"`
}

type ReportEvidence struct {
	ID          string    `json:"id"`
	Observation string    `json:"observation"`
	ObservedAt  time.Time `json:"observedAt"`
	Freshness   Freshness `json:"freshness"`
	Deleted     bool      `json:"deleted"`
	SourceIDs   []string  `json:"sourceIds"`
}

type SourceChainLink struct {
	EvidenceID  string            `json:"evidenceId"`
	Observation string            `json:"observation"`
	SourceID    string            `json:"sourceId"`
	BusinessKey string            `json:"businessKey"`
	Title       string            `json:"title"`
	Locator     string            `json:"locator"`
	Version     string            `json:"version"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CapturedAt  time.Time         `json:"capturedAt"`
	Deleted     bool              `json:"deleted"`
}
