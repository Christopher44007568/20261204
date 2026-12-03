package research

import "time"

// AffectedConclusion is returned whenever shared evidence invalidates one or
// more conclusions. It gives the UI enough data to list every impacted row.
type AffectedConclusion struct {
	ID      string           `json:"id"`
	StudyID string           `json:"studyId"`
	Text    string           `json:"text"`
	Status  ConclusionStatus `json:"status"`
}

// InvalidationResult is used for evidence deletion, freshness changes and
// source deletion. Affected conclusions are always listed in full.
type InvalidationResult struct {
	EvidenceID            string               `json:"evidenceId,omitempty"`
	SourceID              string               `json:"sourceId,omitempty"`
	Freshness             Freshness            `json:"freshness,omitempty"`
	AffectedConclusionIDs []string             `json:"affectedConclusionIds"`
	AffectedConclusions   []AffectedConclusion `json:"affectedConclusions"`
	OccurredAt            time.Time            `json:"occurredAt"`
}

type SourceSnapshot struct {
	ID          string            `json:"id"`
	BusinessKey string            `json:"businessKey"`
	Title       string            `json:"title"`
	Locator     string            `json:"locator"`
	Version     string            `json:"version"`
	Metadata    map[string]string `json:"metadata,omitempty"`
	CapturedAt  time.Time         `json:"capturedAt"`
	Deleted     bool              `json:"deleted"`
}

// CollectionFailure preserves the input source and version even when the
// source object itself has been deleted.
type CollectionFailure struct {
	ID            string         `json:"id"`
	BusinessKey   string         `json:"businessKey"`
	StudyID       string         `json:"studyId,omitempty"`
	InputSource   SourceSnapshot `json:"inputSource"`
	SourceID      string         `json:"sourceId"`
	SourceVersion string         `json:"sourceVersion"`
	ErrorCode     string         `json:"errorCode"`
	Message       string         `json:"message"`
	OccurredAt    time.Time      `json:"occurredAt"`
}

type ResponseSample struct {
	BusinessKey   string            `json:"businessKey"`
	SourceID      string            `json:"sourceId"`
	SourceVersion string            `json:"sourceVersion"`
	Payload       map[string]any    `json:"payload"`
	Metadata      map[string]string `json:"metadata,omitempty"`
	ReceivedAt    time.Time         `json:"receivedAt"`
}
