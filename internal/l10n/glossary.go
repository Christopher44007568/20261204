package l10n

// UpdateGlossary replaces one language's glossary, bumps its version,
// recomputes term violations, and invalidates that language's sign-off.
// Other languages are never affected.
func (s *Store) UpdateGlossary(lang string, rules []TermRule) ([]TermViolation, error) {
	if lang == "" {
		return nil, validation("language must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	s.registerLanguage(lang)
	cp := append([]TermRule(nil), rules...)
	changed := !rulesEqual(s.glossaries[lang], cp)
	s.glossaries[lang] = cp
	if changed {
		s.glossaryVersions[lang]++
		s.invalidate(lang, ReasonGlossaryUpdated)
	}
	return s.checkTermsLocked(lang), nil
}

// TermViolations re-runs the term check and returns the current differences.
func (s *Store) TermViolations(lang string) []TermViolation {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.checkTermsLocked(lang)
}

// GlossaryVersion returns the current glossary version for a language.
func (s *Store) GlossaryVersion(lang string) int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.glossaryVersions[lang]
}

func rulesEqual(a, b []TermRule) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
