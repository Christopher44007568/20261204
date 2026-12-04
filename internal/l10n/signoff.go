package l10n

import "sort"

// ConfigureSteps sets the independent review steps for a language (once).
func (s *Store) ConfigureSteps(lang string, stepNames []string) error {
	if lang == "" {
		return validation("language must not be empty")
	}
	if len(stepNames) == 0 {
		return validation("at least one review step is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.registerLanguage(lang)
	steps := make([]ReviewStep, 0, len(stepNames))
	for _, n := range stepNames {
		if n == "" {
			return validation("review step name must not be empty")
		}
		steps = append(steps, ReviewStep{Name: n})
	}
	s.steps[lang] = steps
	return nil
}

// ApproveStep approves a single review step for a single language.
func (s *Store) ApproveStep(lang, step, by string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	steps, ok := s.steps[lang]
	if !ok {
		return conflict("language %q is not configured", lang)
	}
	for i := range steps {
		if steps[i].Name == step {
			steps[i].Approved = true
			steps[i].By = by
			steps[i].At = now(s.nowFn)
			s.steps[lang] = steps
			return nil
		}
	}
	return conflict("review step %q not found for %q", step, lang)
}

// missingKeysLocked returns source keys the language has no translation for.
// Caller must hold s.mu.
func (s *Store) missingKeysLocked(lang string) []string {
	out := []string{}
	for k := range s.sources {
		if _, ok := s.translations[lang][k]; !ok {
			out = append(out, k)
		}
	}
	sort.Strings(out)
	return out
}

// SignOff completes a language's sign-off when all gates pass. It is
// idempotent: re-submitting a still-valid language returns the existing one.
func (s *Store) SignOff(lang, by string) (*SignOff, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	if _, ok := s.steps[lang]; !ok {
		return nil, conflict("language %q is not configured", lang)
	}
	if existing := s.signOffs[lang]; existing.Valid() {
		return existing, nil
	}
	for _, st := range s.steps[lang] {
		if !st.Approved {
			return nil, conflict("review step %q for %q is not approved", st.Name, lang)
		}
	}
	if mk := s.missingKeysLocked(lang); len(mk) != 0 {
		return nil, conflict("missing translations for keys %v", mk)
	}
	if v := s.checkTermsLocked(lang); len(v) != 0 {
		return nil, conflict("term check failed with %d violation(s)", len(v))
	}

	so := &SignOff{
		Lang: lang, By: by, At: now(s.nowFn),
		SourceRevisions: map[string]int{},
		TranslationRevs: map[string]int{},
		GlossaryVersion: s.glossaryVersions[lang],
		Invalidated:     false,
	}
	for k, src := range s.sources {
		so.SourceRevisions[k] = src.Revision
	}
	for k, tr := range s.translations[lang] {
		so.TranslationRevs[k] = tr.TransRev
	}
	s.signOffs[lang] = so
	return so, nil
}

// Rollback reverts one language's sign-off and review steps while leaving
// every other language's conclusion untouched.
func (s *Store) Rollback(lang string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.steps[lang]; !ok {
		return conflict("language %q is not configured", lang)
	}
	for i := range s.steps[lang] {
		s.steps[lang][i].Approved = false
		s.steps[lang][i].By = ""
		s.steps[lang][i].At = ""
	}
	if so := s.signOffs[lang]; so != nil {
		so.Invalidated = true
		so.InvalidationReasons = append(so.InvalidationReasons, ReasonRolledBack)
	}
	return nil
}

// Status builds the read-only projection for one language.
func (s *Store) Status(lang string) (LanguageStatus, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.steps[lang]; !ok {
		return LanguageStatus{}, conflict("language %q is not configured", lang)
	}
	steps := append([]ReviewStep(nil), s.steps[lang]...)
	return LanguageStatus{
		Lang:            lang,
		Steps:           steps,
		Violations:      s.checkTermsLocked(lang),
		SignOff:         s.signOffs[lang],
		MissingKeys:     s.missingKeysLocked(lang),
		GlossaryVersion: s.glossaryVersions[lang],
	}, nil
}
