package compliance

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
	"time"
)

type Role string

const (
	RoleEmployee Role = "employee"
	RoleManager  Role = "manager"
	RoleFinance  Role = "finance"
)

type ConfirmationStatus string

const (
	StatusPending         ConfirmationStatus = "pending"
	StatusCompleted       ConfirmationStatus = "completed"
	StatusExpired         ConfirmationStatus = "expired"
	StatusCancelled       ConfirmationStatus = "cancelled"
	StatusContested       ConfirmationStatus = "contested"
	StatusEvidenceMissing ConfirmationStatus = "evidence_missing"
)

type TrainingVersion struct {
	ID               string    `json:"id"`
	CourseID         string    `json:"course_id"`
	Title            string    `json:"title"`
	Version          int       `json:"version"`
	ApplicableRoles  []Role    `json:"applicable_roles"`
	DueAfterDays     int       `json:"due_after_days"`
	ExpiresAfterDays int       `json:"expires_after_days"`
	PublishedAt      time.Time `json:"published_at"`
	Active           bool      `json:"active"`
}

type Person struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Role Role   `json:"role"`
}

type Evidence struct {
	ID              string    `json:"id"`
	PersonID        string    `json:"person_id"`
	CourseID        string    `json:"course_id"`
	TrainingVersion string    `json:"training_version_id"`
	Kind            string    `json:"kind"`
	Reference       string    `json:"reference"`
	MockDigest      string    `json:"mock_digest"`
	Verified        bool      `json:"verified"`
	ProvidedAt      time.Time `json:"provided_at"`
}

type Confirmation struct {
	ID                string             `json:"id"`
	PersonID          string             `json:"person_id"`
	PersonNameAtIssue string             `json:"person_name_at_issue"`
	RoleAtIssue       Role               `json:"role_at_issue"`
	CourseID          string             `json:"course_id"`
	TrainingVersionID string             `json:"training_version_id"`
	TrainingVersion   int                `json:"training_version"`
	Title             string             `json:"title"`
	ApplicableRole    Role               `json:"applicable_role"`
	Status            ConfirmationStatus `json:"status"`
	EvidenceID        string             `json:"evidence_id,omitempty"`
	CreatedAt         time.Time          `json:"created_at"`
	DueAt             time.Time          `json:"due_at"`
	CompletedAt       *time.Time         `json:"completed_at,omitempty"`
	CompletedByID     string             `json:"completed_by_id,omitempty"`
	CompletedByName   string             `json:"completed_by_name,omitempty"`
	ExpiresAt         *time.Time         `json:"expires_at,omitempty"`
	ExpiredAt         *time.Time         `json:"expired_at,omitempty"`
	CancelledAt       *time.Time         `json:"cancelled_at,omitempty"`
	UnloadedAt        *time.Time         `json:"unloaded_at,omitempty"`
	ResultState       string             `json:"result_state"`
	Contested         bool               `json:"contested"`
}

type ResultSource struct {
	ID               string    `json:"id"`
	ConfirmationID   string    `json:"confirmation_id"`
	Source           string    `json:"source"`
	Outcome          string    `json:"outcome"`
	ReceivedAt       time.Time `json:"received_at"`
	IngestedAt       time.Time `json:"ingested_at"`
	Late             bool      `json:"late"`
	Applied          bool      `json:"applied"`
	AuditOnly        bool      `json:"audit_only"`
	ContradictsPrior bool      `json:"contradicts_prior"`
}

type AuditEvent struct {
	ID             string         `json:"id"`
	Type           string         `json:"type"`
	ConfirmationID string         `json:"confirmation_id,omitempty"`
	PersonID       string         `json:"person_id,omitempty"`
	Reason         string         `json:"reason,omitempty"`
	Source         string         `json:"source,omitempty"`
	Outcome        string         `json:"outcome,omitempty"`
	Late           bool           `json:"late,omitempty"`
	AuditOnly      bool           `json:"audit_only,omitempty"`
	Details        map[string]any `json:"details,omitempty"`
	OccurredAt     time.Time      `json:"occurred_at"`
}

type ChecklistItem struct {
	ConfirmationID    string             `json:"confirmation_id"`
	CourseID          string             `json:"course_id"`
	Title             string             `json:"title"`
	TrainingVersionID string             `json:"training_version_id"`
	TrainingVersion   int                `json:"training_version"`
	ApplicableRole    Role               `json:"applicable_role"`
	Status            ConfirmationStatus `json:"status"`
	EvidenceID        string             `json:"evidence_id,omitempty"`
	DueAt             time.Time          `json:"due_at"`
	ExpiresAt         *time.Time         `json:"expires_at,omitempty"`
	ExpiredAt         *time.Time         `json:"expired_at,omitempty"`
	CompletedAt       *time.Time         `json:"completed_at,omitempty"`
	CompletedByID     string             `json:"completed_by_id,omitempty"`
	CompletedByName   string             `json:"completed_by_name,omitempty"`
}

type Checklist struct {
	PersonID          string          `json:"person_id"`
	PersonName        string          `json:"person_name"`
	Role              Role            `json:"role"`
	TrainingVersionID string          `json:"training_version_id"`
	GeneratedAt       time.Time       `json:"generated_at"`
	Items             []ChecklistItem `json:"items"`
}

type HistoricalChecklist struct {
	PersonID          string          `json:"person_id"`
	TrainingVersionID string          `json:"training_version_id"`
	TrainingVersion   int             `json:"training_version"`
	CapturedAt        time.Time       `json:"captured_at"`
	CompletedBy       []string        `json:"completed_by"`
	Items             []ChecklistItem `json:"items"`
}

type Reminder struct {
	ID             string     `json:"id"`
	ConfirmationID string     `json:"confirmation_id"`
	PersonID       string     `json:"person_id"`
	ThresholdDays  int        `json:"threshold_days"`
	ScheduledFor   time.Time  `json:"scheduled_for"`
	Status         string     `json:"status"`
	DispatchedAt   *time.Time `json:"dispatched_at,omitempty"`
}

type ResultRequest struct {
	Source     string    `json:"source"`
	Outcome    string    `json:"outcome"`
	ReceivedAt time.Time `json:"received_at"`
}

type CompleteRequest struct {
	EvidenceID    string `json:"evidence_id"`
	CompletedByID string `json:"completed_by_id"`
}

type PublishVersionRequest struct {
	CourseID         string `json:"course_id"`
	Title            string `json:"title"`
	Version          int    `json:"version"`
	ApplicableRoles  []Role `json:"applicable_roles"`
	DueAfterDays     int    `json:"due_after_days"`
	ExpiresAfterDays int    `json:"expires_after_days"`
}

type PublishResult struct {
	Version           TrainingVersion `json:"version"`
	ExpiredCount      int             `json:"expired_count"`
	NewChecklistItems int             `json:"new_checklist_items"`
	ExpiredIDs        []string        `json:"expired_ids"`
}

type EvidenceRequest struct {
	PersonID          string     `json:"person_id"`
	CourseID          string     `json:"course_id"`
	TrainingVersionID string     `json:"training_version_id"`
	Version           int        `json:"version"`
	Kind              string     `json:"kind"`
	Reference         string     `json:"reference"`
	Verified          *bool      `json:"verified"`
	ProvidedAt        *time.Time `json:"provided_at"`
}

type EvidenceResult struct {
	Evidence Evidence `json:"evidence"`
	Created  bool     `json:"created"`
}

type BatchCompleteRequest struct {
	PersonIDs   []string          `json:"person_ids"`
	Role        Role              `json:"role"`
	EvidenceIDs map[string]string `json:"evidence_ids"`
}

type BatchCompleteResult struct {
	CompletedCount int      `json:"completed_count"`
	CompletedIDs   []string `json:"completed_ids"`
}

type RecordResult struct {
	Result          ResultSource   `json:"result"`
	Contradictory   bool           `json:"contradictory"`
	AuditOnly       bool           `json:"audit_only"`
	Reason          string         `json:"reason,omitempty"`
	ExistingSources []ResultSource `json:"existing_sources,omitempty"`
}

type ReminderDispatchResult struct {
	DispatchedCount  int        `json:"dispatched_count"`
	DuplicateSkipped int        `json:"duplicate_skipped"`
	DispatchedIDs    []string   `json:"dispatched_ids"`
	Reminders        []Reminder `json:"reminders"`
}

func StableID(prefix string, parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "\x00")))
	return prefix + "_" + hex.EncodeToString(sum[:8])
}

func MockDigest(parts ...string) string {
	sum := sha256.Sum256([]byte("mock-evidence\x00" + strings.Join(parts, "\x00")))
	return "sha256:" + hex.EncodeToString(sum[:])
}

func NewError(code, message, reason string) *DomainError {
	return &DomainError{Code: code, Message: message, Reason: reason}
}

type DomainError struct {
	Code    string         `json:"code"`
	Message string         `json:"message"`
	Reason  string         `json:"reason"`
	Details map[string]any `json:"details,omitempty"`
}

func (e *DomainError) Error() string {
	return fmt.Sprintf("%s: %s (%s)", e.Code, e.Message, e.Reason)
}
