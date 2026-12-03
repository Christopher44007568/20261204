package research

import "time"

// Freshness describes how current a piece of evidence is.
type Freshness string

const (
	FreshnessFresh   Freshness = "fresh"
	FreshnessAging   Freshness = "aging"
	FreshnessStale   Freshness = "stale"
	FreshnessUnknown Freshness = "unknown"
)

func (f Freshness) Valid() bool {
	switch f {
	case FreshnessFresh, FreshnessAging, FreshnessStale, FreshnessUnknown:
		return true
	default:
		return false
	}
}

// ConclusionStatus is deliberately independent from evidence freshness.
type ConclusionStatus string

const (
	ConclusionPendingReview ConclusionStatus = "pending_review"
	ConclusionConfirmed     ConclusionStatus = "confirmed"
)

// Study is a competitor research project. BusinessKey is the stable external
// identifier used to locate samples and source snapshots.
type Study struct {
	ID          string            `json:"id"`
	BusinessKey string            `json:"businessKey"`
	Name        string            `json:"name"`
	Competitor  string            `json:"competitor"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

// Source is the origin of an observation. It remains addressable after a
// soft delete so failed collections can still report their input source.
type Source struct {
	ID          string            `json:"id"`
	BusinessKey string            `json:"businessKey"`
	Title       string            `json:"title"`
	Locator     string            `json:"locator"`
	Version     string            `json:"version"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CapturedAt  time.Time         `json:"capturedAt"`
	Deleted     bool              `json:"deleted"`
	DeletedAt   *time.Time        `json:"deletedAt,omitempty"`
}

// Evidence keeps observation, source references, time and freshness separate
// from the conclusion that depends on it.
type Evidence struct {
	ID                 string           `json:"id"`
	StudyID            string           `json:"studyId"`
	Observation        string           `json:"observation"`
	SourceIDs          []string         `json:"sourceIds"`
	Sources            []SourceSnapshot `json:"sources"`
	ObservedAt         time.Time        `json:"observedAt"`
	CapturedAt         time.Time        `json:"capturedAt"`
	Freshness          Freshness        `json:"freshness"`
	FreshnessChangedAt time.Time        `json:"freshnessChangedAt"`
	ContentHash        string           `json:"contentHash"`
	Deleted            bool             `json:"deleted"`
	DeletedAt          *time.Time       `json:"deletedAt,omitempty"`
}

// Conclusion only points at evidence. It is never confirmed as a side effect
// of adding, merging or refreshing evidence.
type Conclusion struct {
	ID          string           `json:"id"`
	StudyID     string           `json:"studyId"`
	Text        string           `json:"text"`
	EvidenceIDs []string         `json:"evidenceIds"`
	Status      ConclusionStatus `json:"status"`
	ConfirmedAt *time.Time       `json:"confirmedAt,omitempty"`
	ConfirmedBy string           `json:"confirmedBy,omitempty"`
	Version     int              `json:"version"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

// HistoryEvent is append-only. Invalidation keeps the old decision visible.
type HistoryEvent struct {
	ID           string    `json:"id"`
	StudyID      string    `json:"studyId"`
	Action       string    `json:"action"`
	ConclusionID string    `json:"conclusionId,omitempty"`
	EvidenceID   string    `json:"evidenceId,omitempty"`
	SourceID     string    `json:"sourceId,omitempty"`
	Detail       string    `json:"detail"`
	OccurredAt   time.Time `json:"occurredAt"`
}
