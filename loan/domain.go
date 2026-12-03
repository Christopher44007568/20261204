package loan

import "time"

// CollectionCategory drives category-specific materials and countersigns.
type CollectionCategory string

// TransportMode drives transport-specific materials and countersigns.
type TransportMode string

const (
	CategoryPainting   CollectionCategory = "painting"
	CategorySculpture  CollectionCategory = "sculpture"
	CategoryTextile    CollectionCategory = "textile"
	CategoryCeramic    CollectionCategory = "ceramic"
	CategoryManuscript CollectionCategory = "manuscript"
)

const (
	TransportLand    TransportMode = "land"
	TransportAir     TransportMode = "air"
	TransportSea     TransportMode = "sea"
	TransportCourier TransportMode = "courier_hand_carry"
)

// Source identifies why a requirement applies to an exhibit.
type Source struct {
	ExhibitID   string
	Category    CollectionCategory
	Transport   TransportMode
	ReasonCode  string
	Description string
}

// Material is an application-level document. Shared materials exist once
// and carry the list of exhibits that require them.
type Material struct {
	Code       string
	Title      string
	RequiredBy []Source
}

// Countersign is an application-level sign-off requirement, recomputed
// from the surviving exhibits after every mutation.
type Countersign struct {
	Code       string
	Title      string
	Approver   string
	RequiredBy []Source
}

// Exhibit is one loaned object inside an application.
type Exhibit struct {
	ID         string
	Title      string
	Category   CollectionCategory
	Transports []TransportMode
}

type ApplicationStatus string

const (
	StatusDraft     ApplicationStatus = "draft"
	StatusSubmitted ApplicationStatus = "submitted"
	StatusRecovered ApplicationStatus = "recovered"
)

// Application is the single source of truth for one loan request.
// All exhibits share Version; there is no per-exhibit version, so a
// partial commit can never leave exhibits on different versions.
type Application struct {
	ID           string
	Version      int
	Status       ApplicationStatus
	Exhibits     []Exhibit
	Materials    []Material
	Countersigns []Countersign
	UpdatedAt    time.Time
}

// SourceView is the projection of a Source inside a structured payload.
type SourceView struct {
	ExhibitID   string `json:"exhibitId"`
	Category    string `json:"category"`
	Transport   string `json:"transport"`
	ReasonCode  string `json:"reasonCode"`
	Description string `json:"description"`
}

// MaterialView is one material in the versioned response payload.
type MaterialView struct {
	Code       string       `json:"code"`
	Title      string       `json:"title"`
	Shared     bool         `json:"shared"`
	ExhibitIDs []string     `json:"exhibitIds"`
	Sources    []SourceView `json:"sources"`
}

// CountersignView is one countersign requirement in the payload.
type CountersignView struct {
	Code       string       `json:"code"`
	Title      string       `json:"title"`
	Approver   string       `json:"approver"`
	ExhibitIDs []string     `json:"exhibitIds"`
	Sources    []SourceView `json:"sources"`
}

// Payload is the structured, version-addressed response returned for a
// specific application version.
type Payload struct {
	ApplicationID string            `json:"applicationId"`
	Version       int               `json:"version"`
	Status        ApplicationStatus `json:"status"`
	Exhibits      []Exhibit         `json:"exhibits"`
	Materials     []MaterialView    `json:"materials"`
	Countersigns  []CountersignView `json:"countersigns"`
	GeneratedAt   time.Time         `json:"generatedAt"`
}
