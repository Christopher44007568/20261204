package l10n

import "sort"

// checkTermsLocked recomputes glossary violations for one language.
// A rule fires when the source text contains the source term but the
// translation does not contain the required term.
// Caller must hold s.mu.
func (s *Store) checkTermsLocked(lang string) []TermViolation {
	rules := s.glossaries[lang]
	violations := []TermViolation{}
	for key, tr := range s.translations[lang] {
		src, ok := s.sources[key]
		if !ok {
			continue
		}
		for _, rule := range rules {
			if rule.SourceTerm == "" || rule.RequiredTerm == "" {
				continue
			}
			if contains(src.Text, rule.SourceTerm) && !contains(tr.Text, rule.RequiredTerm) {
				violations = append(violations, TermViolation{
					Key: key, Lang: lang,
					SourceTerm: rule.SourceTerm, RequiredTerm: rule.RequiredTerm,
				})
			}
		}
	}
	sort.Slice(violations, func(i, j int) bool {
		if violations[i].Key != violations[j].Key {
			return violations[i].Key < violations[j].Key
		}
		return violations[i].SourceTerm < violations[j].SourceTerm
	})
	return violations
}

func contains(haystack, needle string) bool {
	if needle == "" {
		return false
	}
	for i := 0; i+len(needle) <= len(haystack); i++ {
		if haystack[i:i+len(needle)] == needle {
			return true
		}
	}
	return false
}

// UpsertTranslation creates or updates one language's translation in place.
// It only ever touches the target language; other languages stay untouched.
func (s *Store) UpsertTranslation(lang, key, text string) error {
	if lang == "" {
		return validation("language must not be empty")
	}
	if key == "" {
		return validation("translation key must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	src, ok := s.sources[key]
	if !ok {
		return conflict("source key %q does not exist", key)
	}
	s.registerLanguage(lang)

	if existing, ok := s.translations[lang][key]; ok && existing.Text == text {
		return nil // unchanged: no revision bump, no invalidation
	}

	transRev := 1
	if existing, ok := s.translations[lang][key]; ok {
		transRev = existing.TransRev + 1
	}
	s.translations[lang][key] = Translation{
		Key: key, Lang: lang, Text: text,
		SourceRev: src.Revision, TransRev: transRev, Updated: now(s.nowFn),
	}
	// Editing this language's translation invalidates only this language.
	s.invalidate(lang, ReasonTranslationEdits)
	return nil
}

// Translation returns one language's translation for a key.
func (s *Store) Translation(lang, key string) (Translation, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	m, ok := s.translations[lang]
	if !ok {
		return Translation{}, false
	}
	tr, ok := m[key]
	return tr, ok
}
