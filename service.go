package research

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

type Clock interface {
	Now() time.Time
}

type SystemClock struct{}

func (SystemClock) Now() time.Time { return time.Now().UTC() }

type Service struct {
	mu    sync.Mutex
	clock Clock

	studies        map[string]*Study
	studyByKey     map[string]string
	sources        map[string]*Source
	sourceByKey    map[string]string
	evidences      map[string]*Evidence
	evidenceByHash map[string]string
	conclusions    map[string]*Conclusion
	history        []HistoryEvent
	failures       []CollectionFailure
	samples        map[string]*ResponseSample
	batchStates    map[string]*BatchState

	studySeq      int
	sourceSeq     int
	evidenceSeq   int
	conclusionSeq int
	historySeq    int
	failureSeq    int
}

func NewService() *Service {
	return NewServiceWithClock(SystemClock{})
}

func NewServiceWithClock(clock Clock) *Service {
	return &Service{
		clock:          clock,
		studies:        map[string]*Study{},
		studyByKey:     map[string]string{},
		sources:        map[string]*Source{},
		sourceByKey:    map[string]string{},
		evidences:      map[string]*Evidence{},
		evidenceByHash: map[string]string{},
		conclusions:    map[string]*Conclusion{},
		samples:        map[string]*ResponseSample{},
		batchStates:    map[string]*BatchState{},
	}
}

func (s *Service) CreateStudy(input StudyInput) (*Study, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	key := strings.TrimSpace(input.BusinessKey)
	if key == "" {
		return nil, validationError(fmt.Errorf("%w: businessKey is required", ErrValidation))
	}
	if _, exists := s.studyByKey[key]; exists {
		return nil, &codedError{code: "CONFLICT", err: fmt.Errorf("%w: businessKey %s already exists", ErrConflict, key)}
	}
	id := strings.TrimSpace(input.ID)
	if id == "" {
		s.studySeq++
		id = fmt.Sprintf("STUDY-%03d", s.studySeq)
	}
	if _, exists := s.studies[id]; exists {
		return nil, &codedError{code: "CONFLICT", err: fmt.Errorf("%w: study %s already exists", ErrConflict, id)}
	}
	now := s.clock.Now()
	study := &Study{
		ID: id, BusinessKey: key, Name: input.Name,
		Competitor: input.Competitor, Metadata: cloneMap(input.Metadata),
		CreatedAt: now, UpdatedAt: now,
	}
	if study.Name == "" {
		study.Name = key
	}
	s.studies[id] = study
	s.studyByKey[key] = id
	s.history = append(s.history, s.historyEventLocked(id, "study_created", "", "", "", "研究项目已创建"))
	return cloneStudy(study), nil
}

func (s *Service) AddSource(input SourceInput) (*Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.addSourceLocked(input)
}

func (s *Service) addSourceLocked(input SourceInput) (*Source, error) {
	id := strings.TrimSpace(input.ID)
	key := strings.TrimSpace(input.BusinessKey)
	var existing *Source
	if id != "" {
		existing = s.sources[id]
	}
	if existing == nil && key != "" {
		if mapped, ok := s.sourceByKey[key]; ok {
			existing = s.sources[mapped]
		}
	}
	if existing != nil {
		if existing.Deleted {
			return nil, sourceDeletedError(fmt.Errorf("%w: source %s", ErrSourceDeleted, existing.ID))
		}
		if key != "" && existing.BusinessKey != "" && existing.BusinessKey != key {
			return nil, &codedError{code: "CONFLICT", err: fmt.Errorf("%w: source businessKey mismatch", ErrConflict)}
		}
		if input.Title != "" {
			existing.Title = input.Title
		}
		if input.Locator != "" {
			existing.Locator = input.Locator
		}
		if input.Version != "" {
			existing.Version = input.Version
		}
		if existing.BusinessKey == "" {
			existing.BusinessKey = key
		}
		existing.Metadata = mergeMaps(existing.Metadata, input.Metadata)
		existing.CapturedAt = s.clock.Now()
		if existing.BusinessKey != "" {
			s.sourceByKey[existing.BusinessKey] = existing.ID
		}
		return cloneSource(existing), nil
	}
	if id == "" {
		s.sourceSeq++
		id = fmt.Sprintf("SOURCE-%03d", s.sourceSeq)
	}
	if _, ok := s.sources[id]; ok {
		return nil, &codedError{code: "CONFLICT", err: fmt.Errorf("%w: source %s already exists", ErrConflict, id)}
	}
	now := s.clock.Now()
	src := &Source{
		ID: id, BusinessKey: key, Title: input.Title, Locator: input.Locator,
		Version: input.Version, Metadata: cloneMap(input.Metadata), CapturedAt: now,
	}
	if src.Version == "" {
		src.Version = "1"
	}
	s.sources[id] = src
	if key != "" {
		s.sourceByKey[key] = id
	}
	return cloneSource(src), nil
}

func (s *Service) GetStudy(idOrBusinessKey string) (*Study, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	study, err := s.studyLocked(idOrBusinessKey)
	if err != nil {
		return nil, err
	}
	return cloneStudy(study), nil
}

func (s *Service) studyLocked(idOrBusinessKey string) (*Study, error) {
	if study, ok := s.studies[idOrBusinessKey]; ok {
		return study, nil
	}
	if id, ok := s.studyByKey[idOrBusinessKey]; ok {
		return s.studies[id], nil
	}
	return nil, notFoundError(fmt.Errorf("%w: study %s", ErrNotFound, idOrBusinessKey))
}

func (s *Service) GetSource(idOrBusinessKey string) (*Source, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	src, err := s.sourceLocked(idOrBusinessKey)
	if err != nil {
		return nil, err
	}
	return cloneSource(src), nil
}

func (s *Service) sourceLocked(idOrBusinessKey string) (*Source, error) {
	if src, ok := s.sources[idOrBusinessKey]; ok {
		return src, nil
	}
	if id, ok := s.sourceByKey[idOrBusinessKey]; ok {
		return s.sources[id], nil
	}
	return nil, notFoundError(fmt.Errorf("%w: source %s", ErrNotFound, idOrBusinessKey))
}

func (s *Service) historyEventLocked(studyID, action, conclusionID, evidenceID, sourceID, detail string) HistoryEvent {
	s.historySeq++
	return HistoryEvent{
		ID: fmt.Sprintf("HIST-%03d", s.historySeq), StudyID: studyID,
		Action: action, ConclusionID: conclusionID, EvidenceID: evidenceID,
		SourceID: sourceID, Detail: detail, OccurredAt: s.clock.Now(),
	}
}

func evidenceFingerprint(studyID, observation string, observedAt time.Time) string {
	canonical := strings.Join([]string{
		studyID, strings.TrimSpace(observation), observedAt.UTC().Format(time.RFC3339Nano),
	}, "\x00")
	sum := sha256.Sum256([]byte(canonical))
	return hex.EncodeToString(sum[:])
}

func sortedIDs(values []string) []string {
	out := append([]string(nil), values...)
	sort.Strings(out)
	return out
}

func containsID(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func appendUnique(values []string, extras ...string) []string {
	for _, extra := range extras {
		if extra != "" && !containsID(values, extra) {
			values = append(values, extra)
		}
	}
	return values
}

func cloneMap(input map[string]string) map[string]string {
	if input == nil {
		return nil
	}
	out := make(map[string]string, len(input))
	for key, value := range input {
		out[key] = value
	}
	return out
}

func mergeMaps(base, extra map[string]string) map[string]string {
	if len(extra) == 0 {
		return cloneMap(base)
	}
	out := cloneMap(base)
	if out == nil {
		out = map[string]string{}
	}
	for key, value := range extra {
		out[key] = value
	}
	return out
}
