package ecr

import (
	"fmt"
	"sort"
	"strings"
)

// SubmitPayload is the request body for create/update. The server only accepts
// keys that belong to the current branch plus shared fields; any key outside
// that set (e.g. a recovery-area field) is rejected so it can never be saved.
type SubmitPayload struct {
	ID          string            `json:"id,omitempty"`
	ChangeType  string            `json:"changeType"`
	BaseVersion int               `json:"baseVersion,omitempty"`
	ObjectKey   string            `json:"objectKey"`
	Fields      map[string]string `json:"fields"`
	Steps       map[string]string `json:"steps"`
	HistoryNotes []HistoryNote    `json:"historyNotes"`
}

// AllowedFieldKeys is the union of shared fields and the branch's own keys.
func AllowedFieldKeys(cfg *Config, changeType string) (map[string]bool, error) {
	branch, ok := cfg.Branch(changeType)
	if !ok {
		return nil, fmt.Errorf("unknown change type %q", changeType)
	}
	allowed := cfg.CommonFieldKeys()
	for key := range branch.FieldKeys() {
		allowed[key] = true
	}
	return allowed, nil
}

// ValidatePayload checks type, allowed keys and required-field completeness.
// Returning the rejected keys explicitly lets the client prove that recovery
// content never enters a submission.
func ValidatePayload(cfg *Config, payload SubmitPayload) ([]string, error) {
	branch, ok := cfg.Branch(payload.ChangeType)
	if !ok {
		return nil, fmt.Errorf("unknown change type %q", payload.ChangeType)
	}
	allowed, err := AllowedFieldKeys(cfg, payload.ChangeType)
	if err != nil {
		return nil, err
	}

	rejected := make([]string, 0)
	for key := range payload.Fields {
		if !allowed[key] {
			rejected = append(rejected, key)
		}
	}
	sort.Strings(rejected)
	if len(rejected) > 0 {
		return rejected, fmt.Errorf("fields do not belong to current path: %s",
			strings.Join(rejected, ", "))
	}

	required := make(map[string]bool)
	for _, field := range cfg.CommonFields {
		if field.Required {
			required[field.Key] = true
		}
	}
	for _, field := range branch.Fields {
		if field.Required {
			required[field.Key] = true
		}
	}
	for _, evidence := range branch.Evidence {
		if evidence.Required {
			required[evidence.Key] = true
		}
	}
	missing := make([]string, 0)
	for key := range required {
		if strings.TrimSpace(payload.Fields[key]) == "" {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		return nil, fmt.Errorf("missing required fields: %s", strings.Join(missing, ", "))
	}

	for key := range payload.Steps {
		if !branch.StepKeys()[key] {
			return nil, fmt.Errorf("step %q does not belong to type %q", key, payload.ChangeType)
		}
	}
	return nil, nil
}

// ObjectKey builds the stable key used to decide whether old records become
// read-only: same change object keeps editing; a different object freezes them.
func ObjectKey(changeType, changeObject string) string {
	return strings.TrimSpace(changeType) + "::" + strings.TrimSpace(changeObject)
}
