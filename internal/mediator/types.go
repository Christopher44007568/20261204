package mediator

import (
	"errors"
	"time"
)

// Capability is a named permission a component may request.
type Capability string

const (
	CapabilityFilePick Capability = "file:pick"
	CapabilityDownload Capability = "download"
	CapabilityToast    Capability = "toast"
)

// AllCapabilities lists every capability a token may carry.
var AllCapabilities = []Capability{
	CapabilityFilePick,
	CapabilityDownload,
	CapabilityToast,
}

// RequestStatus is the lifecycle state of a permission request.
type RequestStatus string

const (
	StatusPending     RequestStatus = "pending"
	StatusGranted     RequestStatus = "granted"
	StatusDenied      RequestStatus = "denied"
	StatusExpired     RequestStatus = "expired"
	StatusInvalidated RequestStatus = "invalidated"
)

// Terminal reports whether the status no longer accepts a user decision.
func (s RequestStatus) Terminal() bool {
	switch s {
	case StatusGranted, StatusDenied, StatusExpired, StatusInvalidated:
		return true
	default:
		return false
	}
}

// SandboxState tracks whether a sandbox is open or closed.
type SandboxState string

const (
	SandboxOpen   SandboxState = "open"
	SandboxClosed SandboxState = "closed"
)

// Token is a short-lived capability token bound to one plugin instance.
type Token struct {
	ID            string       `json:"id"`
	SandboxID     string       `json:"sandboxId"`
	InstanceID    string       `json:"instanceId"`
	Capabilities  []Capability `json:"capabilities"`
	IssuedAt      time.Time    `json:"issuedAt"`
	ExpiresAt     time.Time    `json:"expiresAt"`
	Revoked       bool         `json:"revoked"`
	ExpiredMarked bool         `json:"expiredMarked"`
}

// Expired reports whether the token is past its TTL at time now.
func (t *Token) Expired(now time.Time) bool {
	return t.ExpiredMarked || !now.Before(t.ExpiresAt)
}

// Sandbox groups a plugin instance, its active token and temporary resources.
type Sandbox struct {
	ID         string          `json:"id"`
	InstanceID string          `json:"instanceId"`
	State      SandboxState    `json:"state"`
	Resources  []*TempResource `json:"resources"`
}

// TempResource is a host-managed resource whose lifetime is the sandbox.
type TempResource struct {
	ID        string    `json:"id"`
	SandboxID string    `json:"sandboxId"`
	Kind      string    `json:"kind"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"createdAt"`
	Released  bool      `json:"released"`
}

// PermissionRequest is one capability application routed through the host.
type PermissionRequest struct {
	ID         string        `json:"id"`
	TokenID    string        `json:"tokenId"`
	SandboxID  string        `json:"sandboxId"`
	InstanceID string        `json:"instanceId"`
	Capability Capability    `json:"capability"`
	Status     RequestStatus `json:"status"`
	ResourceID string        `json:"resourceId,omitempty"`
	Reason     string        `json:"reason,omitempty"`
	CreatedAt  time.Time     `json:"createdAt"`
	ResolvedAt time.Time     `json:"resolvedAt,omitempty"`
}

// Domain errors surfaced to the API layer.
var (
	ErrSandboxNotFound    = errors.New("sandbox not found")
	ErrSandboxClosed      = errors.New("sandbox is closed")
	ErrTokenNotFound      = errors.New("token not found")
	ErrTokenRevoked       = errors.New("token has been revoked")
	ErrTokenExpired       = errors.New("token has expired")
	ErrCapabilityMissing  = errors.New("capability not present in token")
	ErrRequestNotFound    = errors.New("permission request not found")
	ErrRequestNotPending  = errors.New("permission request is not pending")
	ErrRequestInvalidated = errors.New("permission request was invalidated")
)
