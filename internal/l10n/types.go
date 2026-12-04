package l10n

import "time"

// SourceText is a source-language entry addressed by a stable text key.
type SourceText struct {
	Key      string `json:"key"`
	Text     string `json:"text"`
	Revision int    `json:"revision"`
	Updated  string `json:"updated"`
}

// Translation is one language's rendering of a source key.
type Translation struct {
	Key       string `json:"key"`
	Lang      string `json:"lang"`
	Text      string `json:"text"`
	SourceRev int    `json:"sourceRev"` // source revision the translation was last reviewed against
	TransRev  int    `json:"transRev"`  // translation content revision
	Updated   string `json:"updated"`
}

// TermRule is a glossary entry scoped to a single language.
type TermRule struct {
	SourceTerm   string `json:"sourceTerm"`
	RequiredTerm string `json:"requiredTerm"`
}

// TermViolation pinpoints a glossary mismatch on one translated key.
type TermViolation struct {
	Key          string `json:"key"`
	Lang         string `json:"lang"`
	SourceTerm   string `json:"sourceTerm"`
	RequiredTerm string `json:"requiredTerm"`
}

// ReviewStep is one independent, per-language review gate.
type ReviewStep struct {
	Name     string `json:"name"`
	Approved bool   `json:"approved"`
	By       string `json:"by,omitempty"`
	At       string `json:"at,omitempty"`
}

// Invalidation reason codes explaining why a sign-off is no longer valid.
const (
	ReasonSourceChanged    = "SOURCE_CHANGED"
	ReasonTranslationEdits = "TRANSLATION_EDITS"
	ReasonGlossaryUpdated  = "GLOSSARY_UPDATED"
	ReasonRolledBack       = "ROLLED_BACK"
)

// SignOff records a language's completed sign-off and the state it was based on.
type SignOff struct {
	Lang                string         `json:"lang"`
	By                  string         `json:"by"`
	At                  string         `json:"at"`
	SourceRevisions     map[string]int `json:"sourceRevisions"`
	TranslationRevs     map[string]int `json:"translationRevs"`
	GlossaryVersion     int            `json:"glossaryVersion"`
	Invalidated         bool           `json:"invalidated"`
	InvalidationReasons []string       `json:"invalidationReasons,omitempty"`
}

// Valid reports whether the sign-off still matches the current language state.
func (s *SignOff) Valid() bool { return s != nil && !s.Invalidated }

// LanguageStatus is a read-only projection for one language.
type LanguageStatus struct {
	Lang            string          `json:"lang"`
	Steps           []ReviewStep    `json:"steps"`
	Violations      []TermViolation `json:"violations"`
	SignOff         *SignOff        `json:"signOff"`
	MissingKeys     []string        `json:"missingKeys"`
	GlossaryVersion int             `json:"glossaryVersion"`
}

// Ready reports whether the language can be published: complete, clean, signed off.
func (l LanguageStatus) Ready() bool {
	if len(l.MissingKeys) != 0 || len(l.Violations) != 0 || !l.SignOff.Valid() {
		return false
	}
	for _, st := range l.Steps {
		if !st.Approved {
			return false
		}
	}
	return true
}

// SourceChangeReport lists the exact keys changed and languages invalidated.
type SourceChangeReport struct {
	ChangedKeys       []string            `json:"changedKeys"`
	AffectedLanguages map[string][]string `json:"affectedLanguages"`
}

// Snapshot is the serializable full state used by save/restore.
type Snapshot struct {
	Sources          map[string]SourceText             `json:"sources"`
	Translations     map[string]map[string]Translation `json:"translations"`
	Glossaries       map[string][]TermRule             `json:"glossaries"`
	GlossaryVersions map[string]int                    `json:"glossaryVersions"`
	Steps            map[string][]ReviewStep           `json:"steps"`
	SignOffs         map[string]*SignOff               `json:"signOffs"`
	Languages        []string                          `json:"languages"`
	TakenAt          string                            `json:"takenAt"`
}

func now(nowFn func() time.Time) string { return nowFn().UTC().Format(time.RFC3339) }
