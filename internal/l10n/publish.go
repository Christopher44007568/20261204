package l10n

// PublishReport summarizes readiness across every configured language.
type PublishReport struct {
	ReadyLanguages  []string `json:"readyLanguages"`
	NotReSignedOff  []string `json:"notReSignedOff"`
	WithViolations  []string `json:"withViolations"`
	WithMissingKeys []string `json:"withMissingKeys"`
	PendingSteps    []string `json:"pendingSteps"`
}

// PublishReadiness lists all languages that are not ready, highlighting
// every language that has no valid sign-off (i.e. not re-signed off).
func (s *Store) PublishReadiness() PublishReport {
	s.mu.RLock()
	defer s.mu.RUnlock()

	rep := PublishReport{
		ReadyLanguages:  []string{},
		NotReSignedOff:  []string{},
		WithViolations:  []string{},
		WithMissingKeys: []string{},
		PendingSteps:    []string{},
	}
	for _, lang := range s.Languages() {
		status := LanguageStatus{
			Steps:       s.steps[lang],
			Violations:  s.checkTermsLocked(lang),
			SignOff:     s.signOffs[lang],
			MissingKeys: s.missingKeysLocked(lang),
		}
		if !status.SignOff.Valid() {
			rep.NotReSignedOff = append(rep.NotReSignedOff, lang)
		}
		if len(status.Violations) != 0 {
			rep.WithViolations = append(rep.WithViolations, lang)
		}
		if len(status.MissingKeys) != 0 {
			rep.WithMissingKeys = append(rep.WithMissingKeys, lang)
		}
		for _, st := range status.Steps {
			if !st.Approved {
				rep.PendingSteps = append(rep.PendingSteps, lang)
				break
			}
		}
		if status.Ready() {
			rep.ReadyLanguages = append(rep.ReadyLanguages, lang)
		}
	}
	return rep
}

// CanPublish reports true only when every language is fully ready.
func (s *Store) CanPublish() bool {
	return len(s.PublishReadiness().ReadyLanguages) == len(s.Languages()) && len(s.Languages()) > 0
}
