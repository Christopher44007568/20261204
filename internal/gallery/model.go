package gallery

import (
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"
	"time"
)

const (
	StatusActive  = "active"
	StatusPaused  = "paused"
	StatusClosed  = "closed"
	DirectionIn   = "in"
	DirectionOut  = "out"
	channelMarker = "isolated-gallery"
)

const (
	PermState         = "state"
	PermTimer         = "timer"
	PermTheme         = "theme"
	PermClipboard     = "clipboard"
	PermNotifications = "notifications"
	PermDemo          = "demo"
)

type Permission struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
}

type MessageSpec struct {
	Type        string `json:"type"`
	Direction   string `json:"direction"`
	Label       string `json:"label"`
	Permission  string `json:"permission,omitempty"`
	Description string `json:"description"`
}

type Plugin struct {
	ID                     string        `json:"id"`
	Name                   string        `json:"name"`
	Tagline                string        `json:"tagline"`
	Description            string        `json:"description"`
	Accent                 string        `json:"accent"`
	Icon                   string        `json:"icon"`
	Entry                  string        `json:"entry"`
	Permissions            []Permission  `json:"permissions"`
	Messages               []MessageSpec `json:"messages"`
	DefaultPermissions     []string      `json:"defaultPermissions"`
	DefaultAllowedMessages []string      `json:"defaultAllowedMessages"`
}

type Stats struct {
	Accepted       int `json:"accepted"`
	Rejected       int `json:"rejected"`
	Events         int `json:"events"`
	Faults         int `json:"faults"`
	IgnoredReplies int `json:"ignoredReplies"`
}

type Instance struct {
	ID              string    `json:"id"`
	PluginID        string    `json:"pluginId"`
	Label           string    `json:"label"`
	Permissions     []string  `json:"permissions"`
	AllowedMessages []string  `json:"allowedMessages"`
	Status          string    `json:"status"`
	Generation      int       `json:"generation"`
	Identity        string    `json:"identity"`
	RebuiltFrom     string    `json:"rebuiltFrom,omitempty"`
	CreatedAt       time.Time `json:"createdAt"`
	UpdatedAt       time.Time `json:"updatedAt"`
	Stats           Stats     `json:"stats"`
}

type Evidence struct {
	RequestID  string    `json:"requestId"`
	Time       time.Time `json:"time"`
	Kind       string    `json:"kind"`
	Method     string    `json:"method,omitempty"`
	Path       string    `json:"path,omitempty"`
	InstanceID string    `json:"instanceId,omitempty"`
	Status     int       `json:"status,omitempty"`
	Code       string    `json:"code,omitempty"`
	Fault      string    `json:"fault,omitempty"`
	Detail     string    `json:"detail,omitempty"`
	LatencyMS  int64     `json:"latencyMs,omitempty"`
}

type FaultSpec struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Description string `json:"description"`
	HTTPStatus  int    `json:"httpStatus"`
	Recovered   bool   `json:"recovered,omitempty"`
}

func newID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate id: %v", err))
	}
	return prefix + hex.EncodeToString(b[:])
}

func newIdentity() string {
	var b [6]byte
	if _, err := rand.Read(b[:]); err != nil {
		panic(fmt.Sprintf("generate identity: %v", err))
	}
	return "realm-" + hex.EncodeToString(b[:])
}

func cloneStrings(in []string) []string {
	if len(in) == 0 {
		return []string{}
	}
	out := make([]string, len(in))
	copy(out, in)
	return out
}

func canonicalStrings(in []string) []string {
	seen := make(map[string]bool, len(in))
	out := make([]string, 0, len(in))
	for _, item := range in {
		item = strings.TrimSpace(item)
		if item == "" || seen[item] {
			continue
		}
		seen[item] = true
		out = append(out, item)
	}
	sort.Strings(out)
	return out
}

func contains(haystack []string, needle string) bool {
	for _, item := range haystack {
		if item == needle {
			return true
		}
	}
	return false
}
