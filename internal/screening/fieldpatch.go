package screening

import (
	"fmt"
	"time"
)

// FieldPatch carries optional field updates. nil pointers mean "unchanged",
// so partial PATCH requests touch only the fields the user actually edited.
type FieldPatch struct {
	ApplicantType     *string  `json:"applicant_type,omitempty"`
	Region            *string  `json:"region,omitempty"`
	ProjectStage      *string  `json:"project_stage,omitempty"`
	RegisteredCapital *float64 `json:"registered_capital,omitempty"`
	OperatingYears    *int     `json:"operating_years,omitempty"`
	CreditRating      *string  `json:"credit_rating,omitempty"`
	ProjectBudget     *float64 `json:"project_budget,omitempty"`
	SelfFundedRatio   *float64 `json:"self_funded_ratio,omitempty"`
	PriorGrantCount   *int     `json:"prior_grant_count,omitempty"`
}

// Apply mutates fields in place and returns the list of changed field paths.
func (p FieldPatch) Apply(f *ApplicationFields) ([]string, error) {
	var changed []string
	if p.ApplicantType != nil && *p.ApplicantType != f.ApplicantType {
		f.ApplicantType = *p.ApplicantType
		changed = append(changed, FieldApplicantType)
	}
	if p.Region != nil && *p.Region != f.Region {
		f.Region = *p.Region
		changed = append(changed, FieldRegion)
	}
	if p.ProjectStage != nil && *p.ProjectStage != f.ProjectStage {
		f.ProjectStage = *p.ProjectStage
		changed = append(changed, FieldProjectStage)
	}
	if p.RegisteredCapital != nil && *p.RegisteredCapital != f.RegisteredCapital {
		if *p.RegisteredCapital < 0 {
			return nil, fmt.Errorf("%w: registered_capital must be non-negative", ErrInvalidInput)
		}
		f.RegisteredCapital = *p.RegisteredCapital
		changed = append(changed, FieldRegisteredCapital)
	}
	if p.OperatingYears != nil && *p.OperatingYears != f.OperatingYears {
		if *p.OperatingYears < 0 {
			return nil, fmt.Errorf("%w: operating_years must be non-negative", ErrInvalidInput)
		}
		f.OperatingYears = *p.OperatingYears
		changed = append(changed, FieldOperatingYears)
	}
	if p.CreditRating != nil && *p.CreditRating != f.CreditRating {
		f.CreditRating = *p.CreditRating
		changed = append(changed, FieldCreditRating)
	}
	if p.ProjectBudget != nil && *p.ProjectBudget != f.ProjectBudget {
		f.ProjectBudget = *p.ProjectBudget
		changed = append(changed, FieldProjectBudget)
	}
	if p.SelfFundedRatio != nil && *p.SelfFundedRatio != f.SelfFundedRatio {
		if *p.SelfFundedRatio < 0 || *p.SelfFundedRatio > 1 {
			return nil, fmt.Errorf("%w: self_funded_ratio must be within [0,1]", ErrInvalidInput)
		}
		f.SelfFundedRatio = *p.SelfFundedRatio
		changed = append(changed, FieldSelfFundedRatio)
	}
	if p.PriorGrantCount != nil && *p.PriorGrantCount != f.PriorGrantCount {
		if *p.PriorGrantCount < 0 {
			return nil, fmt.Errorf("%w: prior_grant_count must be non-negative", ErrInvalidInput)
		}
		f.PriorGrantCount = *p.PriorGrantCount
		changed = append(changed, FieldPriorGrantCount)
	}
	return changed, nil
}

// NewMaterial builds a Material with upload metadata.
func NewMaterial(id, mtype, filename string, size int64, hash string, now time.Time) Material {
	return Material{
		ID:          id,
		Type:        mtype,
		Filename:    filename,
		Size:        size,
		ContentHash: hash,
		UploadedAt:  now.UTC(),
	}
}
