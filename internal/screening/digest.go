package screening

import (
	"fmt"
	"sort"
	"strings"
)

// fieldDigest renders one application field into a stable string so rule
// dependencies can be compared across evaluations.
func fieldDigest(field string, f ApplicationFields) string {
	switch field {
	case FieldApplicantType:
		return f.ApplicantType
	case FieldRegion:
		return f.Region
	case FieldProjectStage:
		return f.ProjectStage
	case FieldRegisteredCapital:
		return fmt.Sprintf("%.2f", f.RegisteredCapital)
	case FieldOperatingYears:
		return fmt.Sprintf("%d", f.OperatingYears)
	case FieldCreditRating:
		return f.CreditRating
	case FieldProjectBudget:
		return fmt.Sprintf("%.2f", f.ProjectBudget)
	case FieldSelfFundedRatio:
		return fmt.Sprintf("%.4f", f.SelfFundedRatio)
	case FieldPriorGrantCount:
		return fmt.Sprintf("%d", f.PriorGrantCount)
	case FieldMaterials:
		types := make([]string, 0, len(f.Materials))
		for mtype, m := range f.Materials {
			types = append(types, mtype+":"+m.ContentHash)
		}
		sort.Strings(types)
		return strings.Join(types, ",")
	default:
		return ""
	}
}
