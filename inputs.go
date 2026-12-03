package research

import "time"

type StudyInput struct {
	ID          string            `json:"id"`
	BusinessKey string            `json:"businessKey"`
	Name        string            `json:"name"`
	Competitor  string            `json:"competitor"`
	Metadata    map[string]string `json:"metadata"`
}

type SourceInput struct {
	ID          string            `json:"id"`
	BusinessKey string            `json:"businessKey"`
	Title       string            `json:"title"`
	Locator     string            `json:"locator"`
	Version     string            `json:"version"`
	Metadata    map[string]string `json:"metadata"`
}

// AddEvidenceInput accepts either registered source IDs or source descriptors.
// A business-key-only source is materialised with a deterministic ID.
type AddEvidenceInput struct {
	StudyID     string        `json:"studyId"`
	Observation string        `json:"observation"`
	SourceID    string        `json:"sourceId"`
	SourceIDs   []string      `json:"sourceIds"`
	Sources     []SourceInput `json:"sources"`
	ObservedAt  time.Time     `json:"observedAt"`
	Freshness   Freshness     `json:"freshness"`
}

type ConclusionInput struct {
	StudyID     string   `json:"studyId"`
	Text        string   `json:"text"`
	EvidenceID  string   `json:"evidenceId"`
	EvidenceIDs []string `json:"evidenceIds"`
}

type AttachEvidenceInput struct {
	EvidenceID string `json:"evidenceId"`
}

type ConfirmConclusionInput struct {
	Reviewer string `json:"reviewer"`
}

type FreshnessInput struct {
	Freshness Freshness `json:"freshness"`
}
