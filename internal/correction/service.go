package correction

import (
	"strings"
	"time"
)

// Service holds the domain rules. All methods are safe for concurrent use
// because Store serializes access with a mutex.
type Service struct {
	store *Store
}

func NewService(st *Store) *Service { return &Service{store: st} }

// --- read models -----------------------------------------------------------

func (svc *Service) ListReferenceData() (map[string]any, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	editions := make([]Edition, 0, len(svc.store.editions))
	for _, ed := range svc.store.editions {
		editions = append(editions, ed)
	}
	paragraphs := make([]Paragraph, 0, len(svc.store.paragraphs))
	for _, p := range svc.store.paragraphs {
		paragraphs = append(paragraphs, p)
	}
	channels := make([]Channel, 0, len(svc.store.channels))
	for _, ch := range svc.store.channels {
		channels = append(channels, ch)
	}
	return map[string]any{
		"editions":   editions,
		"paragraphs": paragraphs,
		"channels":   channels,
	}, nil
}

func (svc *Service) ListCorrections() ([]Correction, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]Correction, 0, len(svc.store.corrections))
	for _, c := range svc.store.corrections {
		out = append(out, c)
	}
	return out, nil
}

func (svc *Service) ListConflicts() ([]Conflict, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]Conflict, 0, len(svc.store.conflicts))
	for _, cf := range svc.store.conflicts {
		out = append(out, cf)
	}
	return out, nil
}

func (svc *Service) ListReleases() ([]ReleasePackage, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]ReleasePackage, len(svc.store.releases))
	copy(out, svc.store.releases)
	return out, nil
}

func (svc *Service) ListDrafts() ([]Draft, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]Draft, 0, len(svc.store.drafts))
	for _, d := range svc.store.drafts {
		out = append(out, d)
	}
	return out, nil
}

func (svc *Service) OperationLog() ([]OperationLog, error) {
	svc.store.mu.Lock()
	defer svc.store.mu.Unlock()

	out := make([]OperationLog, len(svc.store.log))
	copy(out, svc.store.log)
	return out, nil
}

// --- validation ------------------------------------------------------------

type CorrectionInput struct {
	EditionID   string    `json:"editionId"`
	ParagraphID string    `json:"paragraphId"`
	ChannelIDs  []string  `json:"channelIds"`
	ErrorType   ErrorType `json:"errorType"`
	CorrectText string    `json:"correctText"`
	Plan        string    `json:"plan"`
}

type DraftInput struct {
	OwnerType   string    `json:"ownerType"`
	OwnerID     string    `json:"ownerId"`
	EditionID   string    `json:"editionId"`
	ParagraphID string    `json:"paragraphId"`
	ChannelIDs  []string  `json:"channelIds"`
	ErrorType   ErrorType `json:"errorType"`
	Plan        string    `json:"plan"`
	CorrectText string    `json:"correctText"`
}

func (svc *Service) validateSelection(editionID, paragraphID string, channelIDs []string) error {
	ed, ok := svc.store.editions[strings.TrimSpace(editionID)]
	if !ok {
		return badRequest("受影响版本不存在: %q", editionID)
	}
	p, ok := svc.store.paragraphs[strings.TrimSpace(paragraphID)]
	if !ok {
		return badRequest("受影响段落不存在: %q", paragraphID)
	}
	if p.EditionID != ed.ID {
		return badRequest("段落 %s 不属于版本 %s", paragraphID, editionID)
	}
	if len(channelIDs) == 0 {
		return badRequest("至少选择一个传播渠道")
	}
	seen := map[string]bool{}
	for _, id := range channelIDs {
		id = strings.TrimSpace(id)
		if id == "" {
			return badRequest("渠道标识不能为空")
		}
		if seen[id] {
			return badRequest("渠道 %s 重复选择", id)
		}
		seen[id] = true
		if _, ok := svc.store.channels[id]; !ok {
			return badRequest("渠道不存在: %q", id)
		}
	}
	return nil
}

func (svc *Service) validateContent(errorType ErrorType, correctText, plan string) error {
	if !validErrorTypes[errorType] {
		return badRequest("错误类型无效: %q", errorType)
	}
	correctText = strings.TrimSpace(correctText)
	if correctText == "" {
		return badRequest("更正文本不能为空")
	}
	if len([]rune(correctText)) > maxCorrectText {
		return badRequest("更正文本不能超过 %d 字", maxCorrectText)
	}
	plan = strings.TrimSpace(plan)
	if plan == "" {
		return badRequest("传播计划不能为空")
	}
	if len([]rune(plan)) > maxPlan {
		return badRequest("传播计划不能超过 %d 字", maxPlan)
	}
	return nil
}

func nowUTC() time.Time { return time.Now().UTC() }
