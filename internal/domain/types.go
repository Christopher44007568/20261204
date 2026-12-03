package domain

import "time"

// Check categories covered by the pre-publish workflow.
const (
	CheckCopyright   = "copyright"
	CheckLink        = "link"
	CheckSensitive   = "sensitive"
	CheckReleaseNote = "release_note"
)

// Check lifecycle statuses.
const (
	StatusPassed      = "passed"
	StatusFailed      = "failed"
	StatusInvalidated = "invalidated"
	StatusStale       = "stale"
)

// Package lifecycle statuses. Only "published" packages are publishable.
const (
	PackageStaged    = "staged"
	PackagePublished = "published"
	PackageStale     = "stale"
	PackageRevoked   = "revoked"
	PackageFailed    = "failed"
)

// Location anchors a check to a concrete place inside a document.
type Location struct {
	BlockID   string `json:"blockId"`
	BlockKind string `json:"blockKind"`
	Label     string `json:"label"`
	Offset    int    `json:"offset"`
	Length    int    `json:"length"`
}

// Finding is a single fact produced by a check rule.
type Finding struct {
	Code     string   `json:"code"`
	Severity string   `json:"severity"`
	Message  string   `json:"message"`
	Location Location `json:"location"`
	Evidence string   `json:"evidence,omitempty"`
}

// Block is an independently fingerprinted content section.
type Block struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	Label       string    `json:"label"`
	Content     string    `json:"content"`
	Fingerprint string    `json:"fingerprint"`
	UpdatedAt   time.Time `json:"updatedAt"`
}

// ReleaseNote is the human-authored version description of a document.
type ReleaseNote struct {
	Version   string    `json:"version"`
	Date      string    `json:"date"`
	Summary   string    `json:"summary"`
	Digest    string    `json:"digest"`
	UpdatedAt time.Time `json:"updatedAt"`
}

// Check records the result of one rule applied at one document location.
type Check struct {
	ID                 string    `json:"id"`
	DocID              string    `json:"docId"`
	Type               string    `json:"type"`
	Status             string    `json:"status"`
	Location           Location  `json:"location"`
	Findings           []Finding `json:"findings"`
	RuleVersion        string    `json:"ruleVersion"`
	ContentFingerprint string    `json:"contentFingerprint"`
	CheckedAt          time.Time `json:"checkedAt"`
	// RetainedEvidence keeps confirmed basis for copyright/sensitive checks
	// after the check has been invalidated by a content change.
	RetainedEvidence *RetainedEvidence `json:"retainedEvidence,omitempty"`
}

// RetainedEvidence preserves the confirmed basis of a check across invalidation.
type RetainedEvidence struct {
	Findings   []Finding `json:"findings"`
	Reason     string    `json:"reason"`
	RetainedAt time.Time `json:"retainedAt"`
}

// Package is a generated release package record.
type Package struct {
	ID                 string    `json:"id"`
	DocID              string    `json:"docId"`
	Status             string    `json:"status"`
	VersionFingerprint string    `json:"versionFingerprint"`
	ReleaseDigest      string    `json:"releaseDigest,omitempty"`
	CheckSnapshot      []Check   `json:"checkSnapshot"`
	CheckedAt          time.Time `json:"checkedAt"`
	BuiltAt            time.Time `json:"builtAt"`
	ExportPath         string    `json:"exportPath,omitempty"`
	FailureReason      string    `json:"failureReason,omitempty"`
}

// Document is the unit being prepared for publishing.
type Document struct {
	ID          string      `json:"id"`
	Title       string      `json:"title"`
	Blocks      []Block     `json:"blocks"`
	ReleaseNote ReleaseNote `json:"releaseNote"`
	Fingerprint string      `json:"fingerprint"`
	Version     int64       `json:"version"`
	UpdatedAt   time.Time   `json:"updatedAt"`
	Checks      []Check     `json:"checks"`
	Packages    []Package   `json:"packages"`
}
