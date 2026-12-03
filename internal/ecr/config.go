package ecr

// Field describes a single question shown on a branch form.
type Field struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Type     string `json:"type"` // text | textarea | number | date | select
	Options  []string `json:"options,omitempty"`
	Required bool   `json:"required"`
	Help     string `json:"help,omitempty"`
}

// EvidenceRequirement describes evidence the user must provide for a type.
type EvidenceRequirement struct {
	Key      string `json:"key"`
	Label    string `json:"label"`
	Required bool   `json:"required"`
	Help     string `json:"help,omitempty"`
}

// ConfirmStep is one step of the type-specific confirmation procedure.
type ConfirmStep struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// BranchConfig defines questions, evidence and confirm steps for one type.
type BranchConfig struct {
	Type        string               `json:"type"`
	Name        string               `json:"name"`
	Description string               `json:"description"`
	Fields      []Field              `json:"fields"`
	Evidence    []EvidenceRequirement `json:"evidence"`
	Steps       []ConfirmStep        `json:"steps"`
}

// Config is the full branch-form configuration served to the frontend.
type Config struct {
	Types        []BranchConfig `json:"types"`
	CommonFields []Field        `json:"commonFields"`
}

// CommonFieldKeys returns the keys shared by every branch. Shared fields stay
// active across type switches; every other field is branch-specific and moves
// to the recovery area when the user leaves its branch.
func (c *Config) CommonFieldKeys() map[string]bool {
	keys := make(map[string]bool, len(c.CommonFields))
	for _, field := range c.CommonFields {
		keys[field.Key] = true
	}
	return keys
}

// Branch returns the configuration for a change type.
func (c *Config) Branch(changeType string) (BranchConfig, bool) {
	for _, branch := range c.Types {
		if branch.Type == changeType {
			return branch, true
		}
	}
	return BranchConfig{}, false
}

// FieldKeys returns every field key (questions + evidence) owned by a branch.
func (b BranchConfig) FieldKeys() map[string]bool {
	keys := make(map[string]bool, len(b.Fields)+len(b.Evidence))
	for _, field := range b.Fields {
		keys[field.Key] = true
	}
	for _, evidence := range b.Evidence {
		keys[evidence.Key] = true
	}
	return keys
}

// StepKeys returns the confirmation-step keys for a branch.
func (b BranchConfig) StepKeys() map[string]bool {
	keys := make(map[string]bool, len(b.Steps))
	for _, step := range b.Steps {
		keys[step.Key] = true
	}
	return keys
}

// DefaultConfig is the built-in engineering change request branch definition.
func DefaultConfig() *Config {
	return &Config{
		CommonFields: commonFields(),
		Types:        branchConfigs(),
	}
}
