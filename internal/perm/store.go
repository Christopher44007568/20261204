package perm

import (
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"
)

// Sentinel errors used by the API layer to map status codes.
var (
	ErrNotFound          = errors.New("perm: not found")
	ErrUndeclared        = errors.New("perm: capability not declared by plugin manifest")
	ErrInvalidDecision   = errors.New("perm: invalid decision (want allow|deny)")
	ErrInvalidCapability = errors.New("perm: unknown capability")
	ErrBadBundle         = errors.New("perm: invalid configuration bundle")
	ErrReviewClosed      = errors.New("perm: review item already processed")
)

const (
	ExportFormat       = "iframe-plugin-permission-config"
	ExportSchemaV1     = 1
	ReplayPolicyName   = "replay-once-on-timeout"
	defaultCallTimeout = 120 * time.Millisecond
	opDelayOnTimeout   = 260 * time.Millisecond
)

// MessageLogEntry is one delivered plugin -> host message.
type MessageLogEntry struct {
	Seq      int64          `json:"seq"`
	PluginID string         `json:"pluginId"`
	BuildID  string         `json:"buildId"`
	Data     map[string]any `json:"data,omitempty"`
	At       time.Time      `json:"at"`
}

// DownloadRecord is a server-side download ticket created by the gateway.
type DownloadRecord struct {
	ID         string     `json:"id"`
	PluginID   string     `json:"pluginId"`
	BuildID    string     `json:"buildId"`
	Capability Capability `json:"capability"`
	Filename   string     `json:"filename"`
	Content    string     `json:"content"`
	Bytes      int        `json:"bytes"`
	CreatedAt  time.Time  `json:"createdAt"`
}

// Store is the concurrency-safe in-memory authority for the permission matrix.
// All exported methods take the lock; the HTTP layer may call them from many
// parallel UI entries (tabs, widgets, deep links).
type Store struct {
	mu       sync.RWMutex
	now      func() time.Time
	idSeq    int64
	revision int64

	host        HostProfile
	defaults    map[Capability]Decision
	profiles    map[string]PolicyProfile
	plugins     map[string]*Plugin
	builds      map[string][]BuildRecord
	overrides   map[string]Override // key = overrideKey(plugin, build, cap)
	reviews     map[string]*ReviewItem
	reviewOrder []string

	clipboards map[string]string
	kv         map[string]map[string]string
	messages   []MessageLogEntry
	downloads  map[string]DownloadRecord
}

func overrideKey(pluginID, buildID string, cap Capability) string {
	return pluginID + "|" + buildID + "|" + string(cap)
}

func locatorFor(pluginID string, cap Capability) string {
	return fmt.Sprintf("#/matrix/%s/%s", pluginID, cap)
}

func containsCap(list []Capability, want Capability) bool {
	for _, c := range list {
		if c == want {
			return true
		}
	}
	return false
}

func validCapability(c Capability) bool {
	for _, k := range AllCapabilities {
		if k == c {
			return true
		}
	}
	return false
}

// NewStore builds a store seeded with a realistic matrix covering all three
// provenance layers plus undeclared cells and a pre-revoked entry.
func NewStore() *Store {
	return NewStoreWithClock(time.Now)
}

// NewStoreWithClock injects the clock (used by deterministic tests).
func NewStoreWithClock(now func() time.Time) *Store {
	base := time.Date(2026, 12, 4, 9, 0, 0, 0, time.UTC)
	s := &Store{
		now:  now,
		host: HostProfile{Name: "Codex 插件宿主", Capabilities: append([]Capability(nil), AllCapabilities...)},
		defaults: map[Capability]Decision{
			CapClipboard: DecisionDeny,
			CapDownload:  DecisionDeny,
			CapStorage:   DecisionDeny,
			CapMessage:   DecisionAllow,
		},
		profiles: map[string]PolicyProfile{
			"workspace-trusted": {
				ID:   "workspace-trusted",
				Name: "受信工作区策略（继承自宿主）",
				Kind: "group",
				Rules: map[Capability]Decision{
					CapClipboard: DecisionAllow,
					CapStorage:   DecisionAllow,
					CapMessage:   DecisionAllow,
				},
			},
		},
		plugins:    map[string]*Plugin{},
		builds:     map[string][]BuildRecord{},
		overrides:  map[string]Override{},
		reviews:    map[string]*ReviewItem{},
		clipboards: map[string]string{},
		kv:         map[string]map[string]string{},
		downloads:  map[string]DownloadRecord{},
	}

	seed := []Plugin{
		{
			ID: "notes", Name: "便签 Notes", Version: "1.2.0",
			BuildID: "b-notes-v1.2.0", Generation: 1,
			Origin:      "https://plugins.example.local/notes",
			Description: "本地便签，使用存储与消息能力。",
			Profile:     "workspace-trusted",
			Declared:    []Capability{CapStorage, CapMessage},
			InstalledAt: base,
		},
		{
			ID: "clipboard-helper", Name: "剪贴板助手", Version: "2.0.1",
			BuildID: "b-clipboard-helper-v2.0.1", Generation: 1,
			Origin:      "https://plugins.example.local/clipboard-helper",
			Description: "快捷整理剪贴板文本，声明剪贴板与消息。",
			Profile:     "workspace-trusted",
			Declared:    []Capability{CapClipboard, CapMessage},
			InstalledAt: base.Add(2 * time.Hour),
		},
		{
			ID: "exporter", Name: "导出工具 Exporter", Version: "0.9.4",
			BuildID: "b-exporter-v0.9.4", Generation: 1,
			Origin:      "https://plugins.example.local/exporter",
			Description: "把工作区数据导出为文件，声明下载与存储。",
			Profile:     "workspace-trusted",
			Declared:    []Capability{CapDownload, CapStorage},
			InstalledAt: base.Add(4 * time.Hour),
		},
		{
			ID: "chat-widget", Name: "消息小组件", Version: "1.0.0",
			BuildID: "b-chat-widget-v1.0.0", Generation: 1,
			Origin:      "local://chat-widget",
			Description: "仅通过 postMessage 与宿主交互的小组件。",
			Profile:     "",
			Declared:    []Capability{CapMessage},
			InstalledAt: base.Add(6 * time.Hour),
		},
		{
			ID: "image-picker", Name: "图片选择器", Version: "3.1.0",
			BuildID: "b-image-picker-v3.1.0", Generation: 1,
			Origin:      "https://plugins.example.local/image-picker",
			Description: "选取图片并复制/下载，剪贴板已被用户撤回。",
			Profile:     "",
			Declared:    []Capability{CapClipboard, CapDownload},
			InstalledAt: base.Add(8 * time.Hour),
		},
	}
	for i := range seed {
		p := seed[i]
		s.plugins[p.ID] = &p
		s.builds[p.ID] = []BuildRecord{{
			PluginID: p.ID, BuildID: p.BuildID, Generation: p.Generation,
			Current: true, CreatedAt: p.InstalledAt, Note: "初始安装构建",
		}}
	}

	// A pre-existing explicit grant and a pre-existing user revocation make
	// the explicit layer visible on first paint.
	s.overrides[overrideKey("exporter", "b-exporter-v0.9.4", CapDownload)] = Override{
		PluginID: "exporter", BuildID: "b-exporter-v0.9.4", Capability: CapDownload,
		Decision: DecisionAllow, Origin: OriginUser,
		Reason: "用户在矩阵中显式允许下载", CreatedAt: base.Add(9 * time.Hour), UpdatedAt: base.Add(9 * time.Hour),
	}
	s.overrides[overrideKey("image-picker", "b-image-picker-v3.1.0", CapClipboard)] = Override{
		PluginID: "image-picker", BuildID: "b-image-picker-v3.1.0", Capability: CapClipboard,
		Decision: DecisionDeny, Origin: OriginUser,
		Reason: "用户撤回了剪贴板权限", CreatedAt: base.Add(10 * time.Hour), UpdatedAt: base.Add(10 * time.Hour),
	}

	s.seedReviewItemsLocked(base)
	return s
}

// Revision returns the monotonically increasing configuration revision.
func (s *Store) Revision() int64 {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.revision
}

// State returns the cheap polling payload for parallel UI entries.
func (s *Store) State() StateResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return StateResponse{
		Revision:        s.revision,
		OpenReviewItems: s.countOpenReviewsLocked(),
		ServerTime:      s.now(),
	}
}

// Host returns the host capability profile.
func (s *Store) Host() HostProfile {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.host
}

// ListPlugins returns plugins sorted by id for stable rendering.
func (s *Store) ListPlugins() []Plugin {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.listPluginsLocked()
}

func (s *Store) listPluginsLocked() []Plugin {
	ids := make([]string, 0, len(s.plugins))
	for id := range s.plugins {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	out := make([]Plugin, 0, len(ids))
	for _, id := range ids {
		out = append(out, *s.plugins[id])
	}
	return out
}

// GetPlugin returns the current plugin record.
func (s *Store) GetPlugin(id string) (Plugin, bool) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	p, ok := s.plugins[id]
	if !ok {
		return Plugin{}, false
	}
	return *p, true
}

// Builds returns the archived build identities of a plugin, newest first.
func (s *Store) Builds(pluginID string) ([]BuildRecord, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if _, ok := s.plugins[pluginID]; !ok {
		return nil, fmt.Errorf("%w: plugin %q", ErrNotFound, pluginID)
	}
	recs := append([]BuildRecord(nil), s.builds[pluginID]...)
	sort.SliceStable(recs, func(i, j int) bool { return recs[i].Generation > recs[j].Generation })
	return recs, nil
}

// Evaluate computes one matrix cell for the plugin's current build.
func (s *Store) Evaluate(pluginID string, cap Capability) (Cell, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.evaluateLocked(pluginID, cap)
}

func (s *Store) evaluateLocked(pluginID string, cap Capability) (Cell, error) {
	p, ok := s.plugins[pluginID]
	if !ok {
		return Cell{}, fmt.Errorf("%w: plugin %q", ErrNotFound, pluginID)
	}
	if !validCapability(cap) {
		return Cell{}, fmt.Errorf("%w: %q", ErrInvalidCapability, cap)
	}

	label := CapabilityLabels[cap]
	declared := containsCap(p.Declared, cap)
	defaultDecision := s.defaults[cap]
	if defaultDecision == "" {
		defaultDecision = DecisionDeny
	}
	cell := Cell{
		PluginID:        p.ID,
		PluginName:      p.Name,
		BuildID:         p.BuildID,
		Generation:      p.Generation,
		Capability:      cap,
		CapabilityLabel: label,
		Declared:        declared,
		Locator:         locatorFor(p.ID, cap),
		Layers: CellLayers{
			Default: PolicyLayer{
				Decision:  defaultDecision,
				SourceRef: fmt.Sprintf("system-default:%s", cap),
				Active:    false,
			},
		},
	}

	if profileID := p.Profile; profileID != "" {
		if profile, ok := s.profiles[profileID]; ok {
			if decision, ok := profile.Rules[cap]; ok {
				cell.Layers.Inherited = &PolicyLayer{
					Decision:  decision,
					SourceRef: fmt.Sprintf("policy:%s", profileID),
					Profile:   profileID,
				}
			}
		}
	}

	if ov, ok := s.overrides[overrideKey(p.ID, p.BuildID, cap)]; ok {
		ovCopy := ov
		cell.Layers.Explicit = &ovCopy
	}

	switch {
	case !declared:
		// Hard invariant: a capability absent from the plugin manifest can
		// never be auto-allowed merely because the host possesses it or an
		// inherited policy mentions it.
		cell.Effective = DecisionDeny
		cell.Source = SourceUndeclared
		cell.SourceLabel = SourceLabels[SourceUndeclared]
		cell.SourceRef = "plugin-manifest"
		cell.Reason = fmt.Sprintf("插件清单未声明 %s 能力；宿主虽具备该能力，也不得自动放行", label)
	case cell.Layers.Explicit != nil:
		ov := cell.Layers.Explicit
		cell.Effective = ov.Decision
		cell.Source = SourceExplicit
		cell.SourceLabel = SourceLabels[SourceExplicit]
		cell.SourceRef = ov.Origin
		if ov.Reason != "" {
			cell.Reason = ov.Reason
		} else if ov.Decision == DecisionDeny {
			cell.Reason = "用户显式撤回该权限"
		} else {
			cell.Reason = "用户显式覆盖策略，允许该能力"
		}
		cell.Override = ov
	case cell.Layers.Inherited != nil:
		inh := cell.Layers.Inherited
		inh.Active = true
		cell.Layers.Default.Active = false
		cell.Effective = inh.Decision
		cell.Source = SourceInherited
		cell.SourceLabel = SourceLabels[SourceInherited]
		cell.SourceRef = inh.SourceRef
		if inh.Decision == DecisionAllow {
			cell.Reason = fmt.Sprintf("继承自策略组 %s 的授权", p.Profile)
		} else {
			cell.Reason = fmt.Sprintf("继承自策略组 %s 的拒绝规则", p.Profile)
		}
	default:
		cell.Layers.Default.Active = true
		cell.Effective = defaultDecision
		cell.Source = SourceDefault
		cell.SourceLabel = SourceLabels[SourceDefault]
		cell.SourceRef = cell.Layers.Default.SourceRef
		if defaultDecision == DecisionAllow {
			cell.Reason = "系统默认策略允许"
		} else {
			cell.Reason = "系统默认策略拒绝"
		}
	}
	return cell, nil
}

// Matrix returns every plugin x capability cell with full provenance.
func (s *Store) Matrix() MatrixResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.matrixLocked()
}

func (s *Store) matrixLocked() MatrixResponse {
	plugins := s.listPluginsLocked()
	resp := MatrixResponse{
		Revision:    s.revision,
		GeneratedAt: s.now(),
		Host:        s.host,
		Plugins:     plugins,
		Cells:       []Cell{},
	}
	resp.OpenReview = s.countOpenReviewsLocked()
	for _, p := range plugins {
		for _, cap := range AllCapabilities {
			cell, err := s.evaluateLocked(p.ID, cap)
			if err != nil {
				continue
			}
			resp.Cells = append(resp.Cells, cell)
		}
	}
	return resp
}

func (s *Store) countOpenReviewsLocked() int {
	n := 0
	for _, id := range s.reviewOrder {
		if r := s.reviews[id]; r != nil && r.Status == ReviewOpen {
			n++
		}
	}
	return n
}

// SetOverride creates or replaces the explicit decision for a cell on the
// plugin's current build. Only manifest-declared capabilities may be
// overridden.
func (s *Store) SetOverride(pluginID string, cap Capability, decision Decision, origin, batchID, reason string) (Cell, error) {
	if decision != DecisionAllow && decision != DecisionDeny {
		return Cell{}, fmt.Errorf("%w: %q", ErrInvalidDecision, decision)
	}
	if !validCapability(cap) {
		return Cell{}, fmt.Errorf("%w: %q", ErrInvalidCapability, cap)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.setOverrideLocked(pluginID, cap, decision, origin, batchID, reason)
}

// setOverrideLocked applies an override while the write lock is held.
func (s *Store) setOverrideLocked(pluginID string, cap Capability, decision Decision, origin, batchID, reason string) (Cell, error) {
	p, ok := s.plugins[pluginID]
	if !ok {
		return Cell{}, fmt.Errorf("%w: plugin %q", ErrNotFound, pluginID)
	}
	if !containsCap(p.Declared, cap) {
		return Cell{}, fmt.Errorf("%w: plugin %q does not declare %s", ErrUndeclared, pluginID, cap)
	}
	key := overrideKey(pluginID, p.BuildID, cap)
	now := s.now()
	ov := Override{
		PluginID:   pluginID,
		BuildID:    p.BuildID,
		Capability: cap,
		Decision:   decision,
		Origin:     origin,
		BatchID:    batchID,
		Reason:     reason,
		CreatedAt:  now,
		UpdatedAt:  now,
	}
	if existing, had := s.overrides[key]; had {
		ov.CreatedAt = existing.CreatedAt
	}
	s.overrides[key] = ov
	s.revision++
	s.resolveCellReviewsLocked(pluginID, cap, "explicit_"+string(decision))
	return s.evaluateLocked(pluginID, cap)
}

// ClearOverride removes the explicit layer for a cell, falling back to the
// inherited or default decision.
func (s *Store) ClearOverride(pluginID string, cap Capability) (Cell, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plugins[pluginID]
	if !ok {
		return Cell{}, fmt.Errorf("%w: plugin %q", ErrNotFound, pluginID)
	}
	key := overrideKey(pluginID, p.BuildID, cap)
	if _, ok := s.overrides[key]; ok {
		delete(s.overrides, key)
		s.revision++
	}
	return s.evaluateLocked(pluginID, cap)
}

// Revoke records an explicit deny for a capability; the corresponding plugin
// entry becomes ineffective on the next matrix/runtime observation.
func (s *Store) Revoke(pluginID string, cap Capability) (Cell, error) {
	return s.SetOverride(pluginID, cap, DecisionDeny, OriginUser, "", "用户撤回了该权限，插件入口立即失效")
}

// Rebuild issues a new permission identity (build id + generation) for a
// plugin. Explicit grants bound to the previous build are archived and never
// inherited by the new build.
func (s *Store) Rebuild(pluginID string) (Plugin, int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.plugins[pluginID]
	if !ok {
		return Plugin{}, 0, fmt.Errorf("%w: plugin %q", ErrNotFound, pluginID)
	}
	oldBuild := p.BuildID
	archived := 0
	for key, ov := range s.overrides {
		if ov.PluginID == pluginID && ov.BuildID == oldBuild {
			archived++
			_ = key
		}
	}
	for i := range s.builds[pluginID] {
		s.builds[pluginID][i].Current = false
	}
	s.idSeq++
	newBuild := fmt.Sprintf("b-%s-g%d-%06d", p.ID, p.Generation+1, s.idSeq)
	p.Generation++
	p.BuildID = newBuild
	p.InstalledAt = s.now()
	s.builds[pluginID] = append(s.builds[pluginID], BuildRecord{
		PluginID:   pluginID,
		BuildID:    newBuild,
		Generation: p.Generation,
		Current:    true,
		CreatedAt:  p.InstalledAt,
		Note:       "重建生成的新权限身份；旧构建授权不继承",
	})
	// Open inherited review items follow the plugin to its new identity;
	// they remain unhandled and relocatable.
	for _, id := range s.reviewOrder {
		r := s.reviews[id]
		if r.PluginID == pluginID && r.Status == ReviewOpen && r.Kind == ReviewInheritedGrant {
			r.BuildID = newBuild
			r.UpdatedAt = s.now()
			r.Version++
		}
	}
	s.revision++
	return *p, archived, nil
}

// nextID generates a process-unique id with a prefix.
func (s *Store) nextID(prefix string) string {
	s.idSeq++
	return fmt.Sprintf("%s-%d-%d", prefix, s.idSeq, s.now().UnixNano()%1_000_000)
}

// quote joins capability names for warnings.
func quoteCaps(caps []Capability) string {
	parts := make([]string, len(caps))
	for i, c := range caps {
		parts[i] = string(c)
	}
	return strings.Join(parts, ", ")
}

// === REVIEW_AND_RUNTIME ===
