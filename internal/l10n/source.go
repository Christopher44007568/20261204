package l10n

import "sort"

// UpsertSource creates or updates one source text in place (never duplicates).
// Only languages referencing a changed key have their sign-off invalidated.
func (s *Store) UpsertSource(key, text string) (*SourceChangeReport, error) {
	if key == "" {
		return nil, validation("source key must not be empty")
	}
	s.mu.Lock()
	defer s.mu.Unlock()

	report := &SourceChangeReport{ChangedKeys: []string{}, AffectedLanguages: map[string][]string{}}
	existing, ok := s.sources[key]
	if ok && existing.Text == text {
		return report, nil // unchanged content: no invalidation
	}

	rev := 1
	if ok {
		rev = existing.Revision + 1
	}
	s.sources[key] = SourceText{Key: key, Text: text, Revision: rev, Updated: now(s.nowFn)}

	changed := []string{key}
	report.ChangedKeys = changed
	for _, lang := range s.referencingLanguagesLocked(key) {
		s.invalidate(lang, ReasonSourceChanged)
		report.AffectedLanguages[lang] = changed
	}
	return report, nil
}

// UpsertSources applies several source changes and aggregates one report.
func (s *Store) UpsertSources(items map[string]string) (*SourceChangeReport, error) {
	keys := make([]string, 0, len(items))
	for k := range items {
		keys = append(keys, k)
	}
	sort.Strings(keys)

	merged := &SourceChangeReport{ChangedKeys: []string{}, AffectedLanguages: map[string][]string{}}
	langChanged := map[string]map[string]struct{}{}
	for _, k := range keys {
		rep, err := s.UpsertSource(k, items[k])
		if err != nil {
			return nil, err
		}
		merged.ChangedKeys = append(merged.ChangedKeys, rep.ChangedKeys...)
		for lang, ck := range rep.AffectedLanguages {
			if langChanged[lang] == nil {
				langChanged[lang] = map[string]struct{}{}
			}
			for _, c := range ck {
				langChanged[lang][c] = struct{}{}
			}
		}
	}
	for lang, set := range langChanged {
		ks := make([]string, 0, len(set))
		for k := range set {
			ks = append(ks, k)
		}
		sort.Strings(ks)
		merged.AffectedLanguages[lang] = ks
	}
	return merged, nil
}

// Source returns a source entry.
func (s *Store) Source(key string) (SourceText, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	v, ok := s.sources[key]
	return v, ok
}

// SourceKeys returns all source keys in stable order.
func (s *Store) SourceKeys() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	out := make([]string, 0, len(s.sources))
	for k := range s.sources {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}
