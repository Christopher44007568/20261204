package screening

import "time"

// Field paths used for dependency tracking. Every rule declares which of
// these fields it reads; a field edit only invalidates dependent rules.
const (
	FieldApplicantType     = "applicant_type"
	FieldRegion            = "region"
	FieldProjectStage      = "project_stage"
	FieldRegisteredCapital = "registered_capital"
	FieldOperatingYears    = "operating_years"
	FieldCreditRating      = "credit_rating"
	FieldMaterials         = "materials"
	FieldProjectBudget     = "project_budget"
	FieldSelfFundedRatio   = "self_funded_ratio"
	FieldPriorGrantCount   = "prior_grant_count"
)

// Applicant types recognized by the screening rules.
const (
	ApplicantEnterprise  = "enterprise"
	ApplicantResearchOrg = "research_org"
	ApplicantStartup     = "startup"
	ApplicantIndividual  = "individual"
)

// Project stages recognized by the screening rules.
const (
	StageSeed       = "seed"
	StagePrototype  = "prototype"
	StagePilot      = "pilot"
	StageCommercial = "commercial"
)

// ApplicationFields holds every user-editable input of an application.
type ApplicationFields struct {
	ApplicantType     string              `json:"applicant_type"`
	Region            string              `json:"region"`
	ProjectStage      string              `json:"project_stage"`
	RegisteredCapital float64             `json:"registered_capital"`
	OperatingYears    int                 `json:"operating_years"`
	CreditRating      string              `json:"credit_rating"`
	ProjectBudget     float64             `json:"project_budget"`
	SelfFundedRatio   float64             `json:"self_funded_ratio"`
	PriorGrantCount   int                 `json:"prior_grant_count"`
	Materials         map[string]Material `json:"materials"`
}

// Material is an uploaded supporting document. Materials live outside the
// region field so switching regions never removes them.
type Material struct {
	ID          string    `json:"id"`
	Type        string    `json:"type"`
	Filename    string    `json:"filename"`
	Size        int64     `json:"size"`
	ContentHash string    `json:"content_hash"`
	UploadedAt  time.Time `json:"uploaded_at"`
}

// ExceptionStatus values.
const (
	ExceptionActive      = "active"
	ExceptionExpired     = "expired"
	ExceptionRevoked     = "revoked"
	ExceptionNeedsReview = "needs_rereview"
)

// ManualException overrides a failing rule while it is active and the rule
// version still matches the version it was approved against.
type ManualException struct {
	ID             string     `json:"id"`
	RuleID         string     `json:"rule_id"`
	RuleVersion    int        `json:"rule_version"`
	Approver       string     `json:"approver"`
	ApprovalSource string     `json:"approval_source"`
	ReferenceNo    string     `json:"reference_no"`
	Reason         string     `json:"reason"`
	GrantedAt      time.Time  `json:"granted_at"`
	ExpiresAt      time.Time  `json:"expires_at"`
	RevokedAt      *time.Time `json:"revoked_at,omitempty"`
	Status         string     `json:"status"`
	RecheckNote    string     `json:"recheck_note,omitempty"`
}

// IsActive reports whether the exception may override a rule at time now.
func (e ManualException) IsActive(now time.Time) bool {
	if e.Status != ExceptionActive {
		return false
	}
	return now.Before(e.ExpiresAt) || now.Equal(e.ExpiresAt)
}

// RuleResult is the outcome of one rule for one evaluation.
type RuleResult struct {
	RuleID        string   `json:"rule_id"`
	Name          string   `json:"name"`
	Category      string   `json:"category"`
	RuleVersion   int      `json:"rule_version"`
	Passed        bool     `json:"passed"`
	Message       string   `json:"message"`
	DependsOn     []string `json:"depends_on"`
	ExceptionID   string   `json:"exception_id,omitempty"`
	ExceptionNote string   `json:"exception_note,omitempty"`
}

// DecisionPath records how the final decision was derived.
type DecisionPath struct {
	TotalRules        int      `json:"total_rules"`
	PassedRules       []string `json:"passed_rules"`
	FailedRules       []string `json:"failed_rules"`
	OverrideRules     []string `json:"override_rules"`
	ExpiredExceptions []string `json:"expired_exceptions,omitempty"`
	StaleExceptions   []string `json:"stale_exceptions,omitempty"`
	ReusedRules       []string `json:"reused_rules,omitempty"`
	RecomputedRules   []string `json:"recomputed_rules,omitempty"`
}

// Evaluation is the full result of running the engine on an application.
type Evaluation struct {
	At                  time.Time    `json:"at"`
	RuleSetVersion      int          `json:"rule_set_version"`
	Results             []RuleResult `json:"results"`
	Path                DecisionPath `json:"decision_path"`
	Eligible            bool         `json:"eligible"`
	AppliedExceptionIDs []string     `json:"applied_exception_ids,omitempty"`
}

// RunStatus values for screening runs.
const (
	RunDraft              = "draft"
	RunConfirmed          = "confirmed"
	RunSupersededReadOnly = "superseded_readonly"
)

// ScreeningRun is an immutable historical record of one screening action.
type ScreeningRun struct {
	ID              string     `json:"id"`
	ApplicationID   string     `json:"application_id"`
	Action          string     `json:"action"`
	Status          string     `json:"run_status"`
	CreatedAt       time.Time  `json:"created_at"`
	ConfirmedAt     *time.Time `json:"confirmed_at,omitempty"`
	ContentHash     string     `json:"content_hash"`
	Evaluation      Evaluation `json:"evaluation"`
	SourceRequestID string     `json:"source_request_id,omitempty"`
}

// Editable returns false once a run has been confirmed or superseded.
func (r ScreeningRun) Editable() bool {
	return r.Status == RunDraft
}
