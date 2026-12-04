// Package perm implements the iframe plugin permission matrix domain:
// capability policy evaluation with default / inherited / explicit
// provenance, rebuild-safe grant identity, export/import and a replay
// capable capability gateway.
package perm

import (
	"encoding/json"
	"time"
)

// Capability is one of the four iframe plugin capabilities managed by the
// permission matrix.
type Capability string

const (
	CapClipboard Capability = "clipboard" // 剪贴板
	CapDownload  Capability = "download"  // 下载
	CapStorage   Capability = "storage"   // 存储
	CapMessage   Capability = "message"   // 消息 (postMessage)
)

// AllCapabilities is the canonical matrix column order.
var AllCapabilities = []Capability{CapClipboard, CapDownload, CapStorage, CapMessage}

// CapabilityLabels gives the Chinese display name of each capability.
var CapabilityLabels = map[Capability]string{
	CapClipboard: "剪贴板",
	CapDownload:  "下载",
	CapStorage:   "存储",
	CapMessage:   "消息",
}

// CapabilityDescriptions explains what an entry point does.
var CapabilityDescriptions = map[Capability]string{
	CapClipboard: "写入宿主剪贴板（复制文本）",
	CapDownload:  "触发文件下载入口",
	CapStorage:   "读写插件隔离存储",
	CapMessage:   "通过 postMessage 与宿主通信",
}

// Decision is the effective allow/deny result of a matrix cell.
type Decision string

const (
	DecisionAllow Decision = "allow"
	DecisionDeny  Decision = "deny"
)

// Source identifies which policy layer produced a matrix decision.
type Source string

const (
	SourceDefault    Source = "default"    // 系统默认
	SourceInherited  Source = "inherited"  // 继承（宿主/策略组）
	SourceExplicit   Source = "explicit"   // 用户显式覆盖
	SourceUndeclared Source = "undeclared" // 插件清单未声明
)

// SourceLabels are the Chinese matrix badges.
var SourceLabels = map[Source]string{
	SourceDefault:    "默认",
	SourceInherited:  "继承",
	SourceExplicit:   "显式覆盖",
	SourceUndeclared: "未声明",
}

// OverrideOrigin records how an explicit override entered the store.
const (
	OriginUser   = "user"   // 用户在矩阵中操作
	OriginImport = "import" // 由配置导入恢复
)

// ReviewStatus is the lifecycle state of a pending review item.
type ReviewStatus string

const (
	ReviewOpen      ReviewStatus = "open"
	ReviewResolved  ReviewStatus = "resolved"
	ReviewDismissed ReviewStatus = "dismissed"
)

// ReviewKind classifies why an item is in the review queue.
const (
	ReviewInheritedGrant  = "inherited_grant"
	ReviewImportedGrant   = "imported_grant"
	ReviewRuntimeIncident = "runtime_incident"
)

// PolicyLayer is one row of the layered policy cascade for a cell.
type PolicyLayer struct {
	Decision  Decision `json:"decision"`
	SourceRef string   `json:"sourceRef"`
	Profile   string   `json:"profile,omitempty"`
	Active    bool     `json:"active"` // true when this layer wins the cell
}

// Override is an explicit user/imported decision bound to a plugin build.
type Override struct {
	PluginID   string     `json:"pluginId"`
	BuildID    string     `json:"buildId"`
	Capability Capability `json:"capability"`
	Decision   Decision   `json:"decision"`
	Origin     string     `json:"origin"`
	BatchID    string     `json:"importBatchId,omitempty"`
	Reason     string     `json:"reason,omitempty"`
	CreatedAt  time.Time  `json:"createdAt"`
	UpdatedAt  time.Time  `json:"updatedAt"`
}

// Plugin is an iframe plugin manifest plus its current permission identity.
// BuildID changes on every rebuild; grants are bound to BuildID so a rebuilt
// plugin never inherits the previous build's authorizations.
type Plugin struct {
	ID          string       `json:"id"`
	Name        string       `json:"name"`
	Version     string       `json:"version"`
	BuildID     string       `json:"buildId"`
	Generation  int          `json:"generation"`
	Origin      string       `json:"origin"`
	Description string       `json:"description"`
	Profile     string       `json:"profile,omitempty"` // inheritance policy profile id
	Declared    []Capability `json:"declared"`          // manifest-declared capabilities
	InstalledAt time.Time    `json:"installedAt"`
}

// BuildRecord is an archived plugin build identity.
type BuildRecord struct {
	PluginID   string    `json:"pluginId"`
	BuildID    string    `json:"buildId"`
	Generation int       `json:"generation"`
	Current    bool      `json:"current"`
	CreatedAt  time.Time `json:"createdAt"`
	Note       string    `json:"note,omitempty"`
}

// PolicyProfile is an inheritance layer (e.g. a trusted workspace policy).
type PolicyProfile struct {
	ID    string                  `json:"id"`
	Name  string                  `json:"name"`
	Kind  string                  `json:"kind"` // host | group | enterprise
	Rules map[Capability]Decision `json:"rules"`
}

// Cell is one matrix cell: plugin x capability with full provenance.
type Cell struct {
	PluginID        string     `json:"pluginId"`
	PluginName      string     `json:"pluginName"`
	BuildID         string     `json:"buildId"`
	Generation      int        `json:"generation"`
	Capability      Capability `json:"capability"`
	CapabilityLabel string     `json:"capabilityLabel"`
	Declared        bool       `json:"declared"`
	Effective       Decision   `json:"effective"`
	Source          Source     `json:"source"`
	SourceLabel     string     `json:"sourceLabel"`
	SourceRef       string     `json:"sourceRef"`
	Reason          string     `json:"reason,omitempty"`
	Locator         string     `json:"locator"`
	Layers          CellLayers `json:"layers"`
	Override        *Override  `json:"override,omitempty"`
}

// CellLayers exposes the full default -> inherited -> explicit cascade.
type CellLayers struct {
	Default   PolicyLayer  `json:"default"`
	Inherited *PolicyLayer `json:"inherited,omitempty"`
	Explicit  *Override    `json:"explicit,omitempty"`
}

// ReviewItem is a pending/unhandled permission item with a stable locator so
// it can be relocated from any parallel UI entry.
type ReviewItem struct {
	ID          string       `json:"id"`
	Kind        string       `json:"kind"`
	Status      ReviewStatus `json:"status"`
	PluginID    string       `json:"pluginId"`
	BuildID     string       `json:"buildId"`
	Capability  Capability   `json:"capability"`
	Source      Source       `json:"source"`
	SourceLabel string       `json:"sourceLabel"`
	SourceRef   string       `json:"sourceRef"`
	Title       string       `json:"title"`
	Detail      string       `json:"detail"`
	Locator     string       `json:"locator"`
	Route       LocatorRoute `json:"route"`
	Resolution  string       `json:"resolution,omitempty"`
	CreatedAt   time.Time    `json:"createdAt"`
	UpdatedAt   time.Time    `json:"updatedAt"`
	Version     int64        `json:"version"`
}

// LocatorRoute is the structured coordinates of a matrix cell.
type LocatorRoute struct {
	View       string     `json:"view"` // matrix
	PluginID   string     `json:"pluginId"`
	Capability Capability `json:"capability"`
}

// MatrixResponse is the full matrix payload.
type MatrixResponse struct {
	Revision    int64       `json:"revision"`
	GeneratedAt time.Time   `json:"generatedAt"`
	Host        HostProfile `json:"host"`
	Plugins     []Plugin    `json:"plugins"`
	Cells       []Cell      `json:"cells"`
	OpenReview  int         `json:"openReviewItems"`
}

// HostProfile describes the capabilities the host page itself possesses.
// Host capability never grants a plugin anything by itself.
type HostProfile struct {
	Name         string       `json:"name"`
	Capabilities []Capability `json:"capabilities"`
}

// ExportBundle is the portable permission configuration. Source provenance is
// preserved because the full policy layers and overrides are serialized.
type ExportBundle struct {
	Format        string                   `json:"format"`
	SchemaVersion int                      `json:"schemaVersion"`
	ExportedAt    time.Time                `json:"exportedAt"`
	Exporter      string                   `json:"exporter"`
	Host          HostProfile              `json:"host"`
	Defaults      map[Capability]Decision  `json:"defaults"`
	Profiles      map[string]PolicyProfile `json:"profiles"`
	PluginProfile map[string]string        `json:"pluginProfiles"`
	Plugins       []ExportPlugin           `json:"plugins"`
	Matrix        []Cell                   `json:"matrix,omitempty"`
	ReviewItems   []ReviewItem             `json:"reviewItems,omitempty"`
}

// ExportPlugin is a plugin entry in the bundle with its build-bound overrides.
type ExportPlugin struct {
	Plugin
	Overrides []Override `json:"overrides"`
}

// ImportReport summarizes an import operation.
type ImportReport struct {
	BatchID           string         `json:"batchId"`
	ImportedAt        time.Time      `json:"importedAt"`
	PluginsMatched    int            `json:"pluginsMatched"`
	PluginsCreated    int            `json:"pluginsCreated"`
	OverridesSaved    int            `json:"overridesSaved"`
	ProfilesSaved     int            `json:"profilesSaved"`
	ReviewItemsOpened int            `json:"reviewItemsOpened"`
	PreservedSources  map[string]int `json:"preservedSources"`
	Warnings          []string       `json:"warnings"`
}

// InvokeRequest is the body of the capability replay gateway.
type InvokeRequest struct {
	Payload   map[string]any `json:"payload,omitempty"`
	Fault     string         `json:"fault,omitempty"` // ok|timeout_once|timeout_always|error
	TimeoutMS int            `json:"timeoutMs,omitempty"`
}

// InvokeError is the structured failure reason returned by the gateway.
type InvokeError struct {
	Code         string `json:"code"`
	Reason       string `json:"reason"`
	Source       Source `json:"source,omitempty"`
	SourceRef    string `json:"sourceRef,omitempty"`
	LastError    string `json:"lastError,omitempty"`
	Attempts     int    `json:"attempts"`
	ReplayPolicy string `json:"replayPolicy"`
}

// InvokeResponse is the gateway result, including replay accounting.
type InvokeResponse struct {
	OK         bool         `json:"ok"`
	PluginID   string       `json:"pluginId"`
	BuildID    string       `json:"buildId"`
	Capability Capability   `json:"capability"`
	Effective  Decision     `json:"effective"`
	Source     Source       `json:"source"`
	Attempts   int          `json:"attempts"`
	Replayed   bool         `json:"replayed"`
	Result     any          `json:"result,omitempty"`
	Error      *InvokeError `json:"error,omitempty"`
	DurationMS int64        `json:"durationMs"`
	Revision   int64        `json:"revision"`
}

// StateResponse is the cheap polling payload used by parallel UI entries.
type StateResponse struct {
	Revision        int64     `json:"revision"`
	OpenReviewItems int       `json:"openReviewItems"`
	ServerTime      time.Time `json:"serverTime"`
}

// mustJSON is a small helper used by tests/demo if needed.
func mustJSON(v any) []byte {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
