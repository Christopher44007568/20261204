package pub

// SourceObject is the upstream manuscript/source record that the publication
// stage is linked to. The publication case keeps a snapshot so that deleting
// the source later never destroys the saved publication result.
type SourceObject struct {
	ID        string   `json:"id"`
	Title     string   `json:"title"`
	Authors   []string `json:"authors"`
	Venue     string   `json:"venue"`
	Abstract  string   `json:"abstract"`
	Deleted   bool     `json:"deleted"`
	CreatedAt string   `json:"created_at"`
}

// AttachmentVersion is one immutable uploaded version. Every upload appends a
// new version; history is never overwritten.
type AttachmentVersion struct {
	Version    int    `json:"version"`
	Seq        int64  `json:"seq"`
	FileName   string `json:"file_name"`
	Size       int64  `json:"size"`
	MIME       string `json:"mime"`
	SHA256     string `json:"sha256"`
	BlobPath   string `json:"blob_path,omitempty"`
	UploadedAt string `json:"uploaded_at"`
	UploadedBy string `json:"uploaded_by"`
	Note       string `json:"note,omitempty"`
}

// SlotAttachments holds all versions for one active (currently applicable)
// slot.
type SlotAttachments struct {
	SlotID         string              `json:"slot_id"`
	CurrentVersion int                 `json:"current_version"`
	Versions       []AttachmentVersion `json:"versions"`
}

// PendingItem is an attachment set that became unavailable because the article
// type changed or was cleared. It lives in the pending zone until the user
// explicitly confirms cleanup (or restores it). Versions are preserved.
type PendingItem struct {
	ID               string              `json:"id"`
	SlotID           string              `json:"slot_id"`
	SlotLabel        string              `json:"slot_label"`
	FromType         string              `json:"from_type"`
	FromTypeLabel    string              `json:"from_type_label"`
	Reason           string              `json:"reason"` // type_changed | type_cleared | type_deleted
	Versions         []AttachmentVersion `json:"versions"`
	CreatedAt        string              `json:"created_at"`
	CleanupRequested bool                `json:"cleanup_requested"`
	CleanupConfirmed bool                `json:"cleanup_confirmed"`
	CleanedAt        string              `json:"cleaned_at,omitempty"`
	ResolvedAt       string              `json:"resolved_at,omitempty"`
	ResolveAction    string              `json:"resolve_action,omitempty"` // restored | cleaned
}

// DeclHistoryEntry records one declaration state transition.
type DeclHistoryEntry struct {
	Seq  int64  `json:"seq"`
	At   string `json:"at"`
	Kind string `json:"kind"` // confirm | reopen | reset
	Note string `json:"note,omitempty"`
	By   string `json:"by,omitempty"`
}

// DeclarationState is the mutable state of one declaration id. State is kept
// per declaration id across type switches so returning to a type restores it.
type DeclarationState struct {
	DeclID       string             `json:"decl_id"`
	State        string             `json:"state"` // open | confirmed | reopened
	ConfirmedSeq int64              `json:"confirmed_seq,omitempty"`
	ConfirmedAt  string             `json:"confirmed_at,omitempty"`
	ConfirmedBy  string             `json:"confirmed_by,omitempty"`
	ReopenCount  int                `json:"reopen_count"`
	ReopenReason string             `json:"reopen_reason,omitempty"`
	History      []DeclHistoryEntry `json:"history"`
}

// SupplementRound records one "submit supplementary materials" action and the
// declarations it reopened.
type SupplementRound struct {
	Round      int      `json:"round"`
	At         string   `json:"at"`
	RequestID  string   `json:"request_id,omitempty"`
	Note       string   `json:"note,omitempty"`
	CutoffSeq  int64    `json:"cutoff_seq"`
	AddedSlots []string `json:"added_slots"`
	Reopened   []string `json:"reopened"`
	Kept       []string `json:"kept_confirmed"`
}

// RequestListItem is one row of the generated supplement request list.
type RequestListItem struct {
	Key      string `json:"key"`
	Kind     string `json:"kind"` // attachment | declaration
	ID       string `json:"id"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Reason   string `json:"reason"`
	TestID   string `json:"testid"`
}

// RequestList is a generated supplementary-material request document.
type RequestList struct {
	No          int               `json:"no"`
	GeneratedAt string            `json:"generated_at"`
	RequestID   string            `json:"request_id,omitempty"`
	ArticleType string            `json:"article_type"`
	Items       []RequestListItem `json:"items"`
	Text        string            `json:"text"`
}

// Event is an append-only workflow audit entry.
type Event struct {
	Seq       int64  `json:"seq"`
	At        string `json:"at"`
	Kind      string `json:"kind"`
	Message   string `json:"message"`
	RequestID string `json:"request_id,omitempty"`
}

// StaleEntry records a discarded stale callback/request (留痕).
type StaleEntry struct {
	Seq       int64  `json:"seq"`
	At        string `json:"at"`
	Kind      string `json:"kind"` // stale_revision | stale_callback
	RequestID string `json:"request_id,omitempty"`
	Detail    string `json:"detail"`
}

// Submission is the final accepted intake result.
type Submission struct {
	ID          string           `json:"id"`
	SubmittedAt string           `json:"submitted_at"`
	By          string           `json:"by"`
	ArticleType string           `json:"article_type"`
	Manifest    MaterialManifest `json:"manifest"`
	RequestNo   int              `json:"request_no,omitempty"`
}

// MaterialEntry is one line of the final material set.
type MaterialEntry struct {
	SlotID         string              `json:"slot_id"`
	Label          string              `json:"label"`
	Required       bool                `json:"required"`
	CurrentVersion int                 `json:"current_version"`
	VersionCount   int                 `json:"version_count"`
	Versions       []AttachmentVersion `json:"versions"`
}

// MaterialManifest is the exact final material collection submitted.
type MaterialManifest struct {
	Materials       []MaterialEntry `json:"materials"`
	Declarations    []string        `json:"declarations"`
	PendingExcluded []string        `json:"pending_excluded"`
}

// Case is the persisted publication intake case (the saved result).
type Case struct {
	ID            string                       `json:"id"`
	SourceID      string                       `json:"source_id"`
	Source        *SourceObject                `json:"source,omitempty"`
	SourceDeleted bool                         `json:"source_deleted"`
	Title         string                       `json:"title"`
	ArticleType   string                       `json:"article_type"`
	Revision      int64                        `json:"revision"`
	Seq           int64                        `json:"seq"`
	PendingSeq    int                          `json:"pending_seq"`
	Status        string                       `json:"status"` // draft | submitted
	Attachments   map[string]*SlotAttachments  `json:"attachments"`
	Pending       []*PendingItem               `json:"pending"`
	Declarations  map[string]*DeclarationState `json:"declarations"`
	Rounds        []SupplementRound            `json:"rounds"`
	RequestLists  []RequestList                `json:"request_lists"`
	Submission    *Submission                  `json:"submission,omitempty"`
	Events        []Event                      `json:"events"`
	StaleLog      []StaleEntry                 `json:"stale_log"`
	CreatedAt     string                       `json:"created_at"`
	UpdatedAt     string                       `json:"updated_at"`
}

// DB is the root persisted document.
type DB struct {
	Cases   map[string]*Case         `json:"cases"`
	Sources map[string]*SourceObject `json:"sources"`
}
