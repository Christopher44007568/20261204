// Package netstub defines the boundary between the rewriter and any
// network access. The rewriter only ever talks to the Fetcher interface;
// the default implementation is fully offline so link rewriting and
// preview stay isolated from external networks.
package netstub

import (
	"errors"
	"fmt"
	"strings"
)

// Fetcher retrieves remote metadata. Implementations must preserve the
// metadata the rewriter needs (status, content type, final URL).
type Fetcher interface {
	Head(url string) (Meta, error)
}

// Meta is the minimal remote metadata the rewriter keeps.
type Meta struct {
	URL         string `json:"url"`
	FinalURL    string `json:"final_url"`
	Status      int    `json:"status"`
	ContentType string `json:"content_type"`
	FromCache   bool   `json:"from_cache"`
}

// ErrOffline is returned by Offline for every external request.
var ErrOffline = errors.New("netstub: external network access is disabled")

// Offline is the default Fetcher: it never touches the network. Local
// (loopback) preview URLs are answered from an in-memory table so the
// isolated preview can still verify jumps.
type Offline struct {
	local map[string]Meta
}

// NewOffline returns an offline fetcher.
func NewOffline() *Offline {
	return &Offline{local: make(map[string]Meta)}
}

// RegisterLocal teaches the stub about a loopback preview URL.
func (o *Offline) RegisterLocal(url string, m Meta) {
	o.local[url] = m
}

// Head implements Fetcher without any external I/O.
func (o *Offline) Head(url string) (Meta, error) {
	if isLoopback(url) {
		if m, ok := o.local[url]; ok {
			m.FromCache = true
			return m, nil
		}
		return Meta{}, fmt.Errorf("netstub: unknown local url %q: %w", url, ErrOffline)
	}
	return Meta{}, fmt.Errorf("netstub: refused external url %q: %w", url, ErrOffline)
}

func isLoopback(url string) bool {
	lower := strings.ToLower(url)
	return strings.HasPrefix(lower, "http://127.0.0.1") ||
		strings.HasPrefix(lower, "http://localhost") ||
		strings.HasPrefix(lower, "http://[::1]")
}
