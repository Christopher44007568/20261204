package l10n

import (
	"sort"
	"sync"
	"time"
)

// Store is the concurrency-safe in-memory localization sign-off state.
type Store struct {
	mu               sync.RWMutex
	nowFn            func() time.Time
	sources          map[string]SourceText
	translations     map[string]map[string]Translation // lang -> key -> Translation
	glossaries       map[string][]TermRule             // lang -> rules
	glossaryVersions map[string]int                    // lang -> version
	steps            map[string][]ReviewStep           // lang -> ordered steps
	signOffs         map[string]*SignOff               // lang -> sign-off
	languages        map[string]struct{}
}

// NewStore creates an empty store using the real clock.
func NewStore() *Store {
	return &Store{
		nowFn:            time.Now,
		sources:          map[string]SourceText{},
		translations:     map[string]map[string]Translation{},
		glossaries:       map[string][]TermRule{},
		glossaryVersions: map[string]int{},
		steps:            map[string][]ReviewStep{},
		signOffs:         map[string]*SignOff{},
		languages:        map[string]struct{}{},
	}
}

// withClock overrides the clock (used by tests for deterministic timestamps).
func (s *Store) withClock(fn func() time.Time) *Store {
	s.nowFn = fn
	return s
}

// registerLanguage creates the per-language bookkeeping exactly once.
func (s *Store) registerLanguage(lang string) {
	if _, ok := s.languages[lang]; ok {
		return
	}
	s.languages[lang] = struct{}{}
	s.translations[lang] = map[string]Translation{}
	s.glossaries[lang] = nil
	s.glossaryVersions[lang] = 0
	s.steps[lang] = nil
	s.signOffs[lang] = nil
}

// Languages returns the registered languages in stable order.
func (s *Store) Languages() []string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.languagesLocked()
}

// languagesLocked returns languages; caller must hold s.mu (read or write).
func (s *Store) languagesLocked() []string {
	out := make([]string, 0, len(s.languages))
	for lang := range s.languages {
		out = append(out, lang)
	}
	sort.Strings(out)
	return out
}

// referencingLanguages returns languages that hold a translation for key.
// Caller must hold s.mu.
func (s *Store) referencingLanguagesLocked(key string) []string {
	out := []string{}
	for _, lang := range s.languagesLocked() {
		if _, ok := s.translations[lang][key]; ok {
			out = append(out, lang)
		}
	}
	return out
}

// invalidate marks a language's sign-off invalid with a reason (no-op if none).
func (s *Store) invalidate(lang, reason string) {
	so := s.signOffs[lang]
	if so == nil {
		return
	}
	so.Invalidated = true
	for _, r := range so.InvalidationReasons {
		if r == reason {
			return
		}
	}
	so.InvalidationReasons = append(so.InvalidationReasons, reason)
}
