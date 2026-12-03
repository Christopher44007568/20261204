package correction

import "time"

// ErrorType enumerates the supported kinds of publication errors.
type ErrorType string

const (
	ErrorTypo        ErrorType = "typo"
	ErrorFactual     ErrorType = "factual"
	ErrorAttribution ErrorType = "attribution"
	ErrorFormatting  ErrorType = "formatting"
	ErrorOmission    ErrorType = "omission"
)

// CorrectionStatus is the lifecycle state of a correction request.
type CorrectionStatus string

const (
	StatusDraft     CorrectionStatus = "draft"
	StatusPending   CorrectionStatus = "pending"
	StatusMerged    CorrectionStatus = "merged"
	StatusWithdrawn CorrectionStatus = "withdrawn"
	StatusPublished CorrectionStatus = "published"
)

// Edition is a published publication version.
type Edition struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Version   string `json:"version"`
	Published string `json:"published"`
}

// Paragraph is a locatable paragraph inside an edition.
type Paragraph struct {
	ID        string `json:"id"`
	EditionID string `json:"editionId"`
	Sequence  int    `json:"sequence"`
	Text      string `json:"text"`
}

// Channel is an independent distribution outlet for release packages.
type Channel struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Correction is a publication correction request.
type Correction struct {
	ID           string           `json:"id"`
	EditionID    string           `json:"editionId"`
	ParagraphID  string           `json:"paragraphId"`
	ChannelIDs   []string         `json:"channelIds"`
	ErrorType    ErrorType        `json:"errorType"`
	OriginalText string           `json:"originalText"`
	CorrectText  string           `json:"correctText"`
	Plan         string           `json:"plan"`
	Status       CorrectionStatus `json:"status"`
	Revision     int              `json:"revision"`
	CreatedAt    time.Time        `json:"createdAt"`
	UpdatedAt    time.Time        `json:"updatedAt"`
	History      []HistoryEntry   `json:"history"`
}

// HistoryEntry is an immutable event on a correction record.
type HistoryEntry struct {
	At       time.Time `json:"at"`
	Action   string    `json:"action"`
	Detail   string    `json:"detail"`
	Revision int       `json:"revision"`
}

// Conflict groups pending corrections that touch the same paragraph.
type Conflict struct {
	ID            string     `json:"id"`
	EditionID     string     `json:"editionId"`
	ParagraphID   string     `json:"paragraphId"`
	CorrectionIDs []string   `json:"correctionIds"`
	Resolved      bool       `json:"resolved"`
	MergedInto    string     `json:"mergedInto,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	ResolvedAt    *time.Time `json:"resolvedAt,omitempty"`
}

// ReleasePackage is an independent per-channel release manifest.
type ReleasePackage struct {
	ID          string        `json:"id"`
	ChannelID   string        `json:"channelId"`
	GeneratedAt time.Time     `json:"generatedAt"`
	Items       []ReleaseItem `json:"items"`
}

// ReleaseItem is one correction entry inside a release package.
type ReleaseItem struct {
	CorrectionID string    `json:"correctionId"`
	EditionID    string    `json:"editionId"`
	ParagraphID  string    `json:"paragraphId"`
	ErrorType    ErrorType `json:"errorType"`
	CorrectText  string    `json:"correctText"`
	Plan         string    `json:"plan"`
	Revision     int       `json:"revision"`
}

// Draft is staged form content that always records its owning object so a
// checkpoint rollback can restore it to the right place.
type Draft struct {
	OwnerType   string    `json:"ownerType"`
	OwnerID     string    `json:"ownerId"`
	EditionID   string    `json:"editionId"`
	ParagraphID string    `json:"paragraphId"`
	ChannelIDs  []string  `json:"channelIds"`
	ErrorType   ErrorType `json:"errorType"`
	CorrectText string    `json:"correctText"`
	Plan        string    `json:"plan"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// Checkpoint is a restore point of the full application state.
type Checkpoint struct {
	ID          string                `json:"id"`
	Label       string                `json:"label"`
	CreatedAt   time.Time             `json:"createdAt"`
	Corrections map[string]Correction `json:"-"`
	Conflicts   map[string]Conflict   `json:"-"`
	Releases    []ReleasePackage      `json:"-"`
	Drafts      []Draft               `json:"-"`
	Log         []OperationLog        `json:"-"`
	Counter     int                   `json:"-"`
}

// OperationLog is an append-only entry describing an accepted write.
type OperationLog struct {
	Seq      int       `json:"seq"`
	At       time.Time `json:"at"`
	Entry    string    `json:"entry"`
	Action   string    `json:"action"`
	TargetID string    `json:"targetId"`
	Detail   string    `json:"detail"`
}
