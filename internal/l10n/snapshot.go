package l10n

import "sort"

// Snapshot exports the full serializable state.
func (s *Store) Snapshot() Snapshot {
	s.mu.RLock()
	defer s.mu.RUnlock()

	snap := Snapshot{
		Sources:          map[string]SourceText{},
		Translations:     map[string]map[string]Translation{},
		Glossaries:       map[string][]TermRule{},
		GlossaryVersions: map[string]int{},
		Steps:            map[string][]ReviewStep{},
		SignOffs:         map[string]*SignOff{},
		Languages:        s.Languages(),
		TakenAt:          now(s.nowFn),
	}
	for k, v := range s.sources {
		snap.Sources[k] = v
	}
	for lang, m := range s.translations {
		cp := map[string]Translation{}
		for k, v := range m {
			cp[k] = v
		}
		snap.Translations[lang] = cp
	}
	for lang, rules := range s.glossaries {
		snap.Glossaries[lang] = append([]TermRule(nil), rules...)
		snap.GlossaryVersions[lang] = s.glossaryVersions[lang]
	}
	for lang, steps := range s.steps {
		snap.Steps[lang] = append([]ReviewStep(nil), steps...)
	}
	for lang, so := range s.signOffs {
		if so == nil {
			continue
		}
		cp := *so
		snap.SignOffs[lang] = &cp
	}
	return snap
}

// RestoreFilter optionally limits which objects a restore touches.
type RestoreFilter struct {
	Languages []string // only these languages; empty means all
	Keys      []string // only these source keys; empty means all
}

func (f RestoreFilter) langAllowed(lang string) bool {
	if len(f.Languages) == 0 {
		return true
	}
	for _, l := range f.Languages {
		if l == lang {
			return true
		}
	}
	return false
}

func (f RestoreFilter) keyAllowed(key string) bool {
	if len(f.Keys) == 0 {
		return true
	}
	for _, k := range f.Keys {
		if k == key {
			return true
		}
	}
	return false
}

// RestoreReport counts what a restore created versus updated in place.
type RestoreReport struct {
	SourcesCreated      int `json:"sourcesCreated"`
	SourcesUpdated      int `json:"sourcesUpdated"`
	TranslationsCreated int `json:"translationsCreated"`
	TranslationsUpdated int `json:"translationsUpdated"`
	GlossariesUpdated   int `json:"glossariesUpdated"`
	StepsUpdated        int `json:"stepsUpdated"`
	SignOffsRestored    int `json:"signOffsRestored"`
}

// Restore merges a snapshot into the store. Existing objects are updated in
// place rather than duplicated; missing ones are created. An optional filter
// restricts which languages/keys are restored.
func (s *Store) Restore(snap Snapshot, filter RestoreFilter) RestoreReport {
	s.mu.Lock()
	defer s.mu.Unlock()

	rep := RestoreReport{}
	keys := make([]string, 0, len(snap.Sources))
	for k := range snap.Sources {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if !filter.keyAllowed(k) {
			continue
		}
		incoming := snap.Sources[k]
		if _, exists := s.sources[k]; exists {
			rep.SourcesUpdated++
		} else {
			rep.SourcesCreated++
		}
		s.sources[k] = incoming // upsert: same key, no duplicate
	}

	langs := append([]string(nil), snap.Languages...)
	sort.Strings(langs)
	for _, lang := range langs {
		if !filter.langAllowed(lang) {
			continue
		}
		s.registerLanguage(lang)

		if rules, ok := snap.Glossaries[lang]; ok {
			s.glossaries[lang] = append([]TermRule(nil), rules...)
			if v, ok := snap.GlossaryVersions[lang]; ok {
				s.glossaryVersions[lang] = v
			}
			rep.GlossariesUpdated++
		}
		if steps, ok := snap.Steps[lang]; ok {
			s.steps[lang] = append([]ReviewStep(nil), steps...)
			rep.StepsUpdated++
		}

		for _, tr := range snap.Translations[lang] {
			if !filter.keyAllowed(tr.Key) {
				continue
			}
			if _, exists := s.translations[lang][tr.Key]; exists {
				rep.TranslationsUpdated++
			} else {
				rep.TranslationsCreated++
			}
			s.translations[lang][tr.Key] = tr // upsert by (lang,key)
		}

		if so, ok := snap.SignOffs[lang]; ok && so != nil {
			cp := *so
			s.signOffs[lang] = &cp
			rep.SignOffsRestored++
		}
	}
	return rep
}
