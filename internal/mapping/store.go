// Package mapping stores old->new path mappings for the content-pack link
// rewriter. Lookup is case-insensitive, relative-path aware and tolerant of
// duplicated directory segments. Conflicting targets are held for
// confirmation instead of being applied.
package mapping

import (
	"fmt"
	"path"
	"sort"
	"strings"
	"time"
)

// Entry is a single old->new path mapping with provenance metadata.
type Entry struct {
	ID        string    `json:"id"`
	Old       string    `json:"old"`
	New       string    `json:"new"`
	Source    string    `json:"source"` // where this mapping came from (import file, user edit, ...)
	UpdatedAt time.Time `json:"updated_at"`
}

// Conflict records two or more old paths that normalize to the same target
// and therefore need manual confirmation before either is applied.
type Conflict struct {
	Target string   `json:"target"`
	Olds   []string `json:"olds"`
	Reason string   `json:"reason"`
}

// Store keeps mappings indexed by normalized old path.
type Store struct {
	entries   map[string]*Entry // normalized old -> entry
	pending   []Conflict        // conflicting targets awaiting confirmation
	clock     func() time.Time
	listeners []func(id string)
}

// NewStore returns an empty mapping store.
func NewStore() *Store {
	return &Store{
		entries: make(map[string]*Entry),
		clock:   time.Now,
	}
}

// Normalize canonicalizes an old path for comparison:
//   - backslashes become slashes
//   - case is folded (case-insensitive matching)
//   - "." / ".." and duplicate slashes are resolved
//   - duplicated consecutive directory segments ("docs/docs/x") collapse
func Normalize(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	p = strings.TrimSpace(p)
	p = strings.TrimPrefix(p, "/")
	clean := path.Clean(p)
	if clean == "." {
		return ""
	}
	parts := strings.Split(clean, "/")
	out := parts[:0]
	for _, seg := range parts {
		if len(out) > 0 && strings.EqualFold(out[len(out)-1], seg) {
			continue // duplicated directory segment
		}
		out = append(out, seg)
	}
	return strings.ToLower(strings.Join(out, "/"))
}

// Resolve turns a raw link found on a page into a normalized lookup key.
// Relative links are resolved against the directory of the referring page.
func Resolve(rawLink, pagePath string) string {
	link := strings.SplitN(rawLink, "#", 2)[0]
	link = strings.SplitN(link, "?", 2)[0]
	if link == "" {
		return ""
	}
	if !strings.HasPrefix(link, "/") && pagePath != "" {
		link = path.Join(path.Dir(pagePath), link)
	}
	return Normalize(link)
}

// OnChange registers a callback fired with the mapping ID after each Set.
func (s *Store) OnChange(fn func(id string)) {
	s.listeners = append(s.listeners, fn)
}

// Set adds or replaces a mapping. If the new target collides with a target
// already claimed by a different old path, the mapping is NOT applied; both
// old paths are recorded as a pending conflict instead.
func (s *Store) Set(e Entry) error {
	key := Normalize(e.Old)
	if key == "" {
		return fmt.Errorf("mapping: empty old path")
	}
	if Normalize(e.New) == "" {
		return fmt.Errorf("mapping: empty new path for %q", e.Old)
	}
	if e.ID == "" {
		e.ID = key
	}
	e.UpdatedAt = s.clock().UTC()

	target := Normalize(e.New)
	for otherKey, other := range s.entries {
		if otherKey != key && Normalize(other.New) == target {
			s.addPending(Conflict{
				Target: e.New,
				Olds:   []string{other.Old, e.Old},
				Reason: "duplicate target: two old paths map to the same new path",
			})
			return fmt.Errorf("mapping: target %q conflicts with existing mapping for %q; held for confirmation", e.New, other.Old)
		}
	}
	s.entries[key] = &e
	for _, fn := range s.listeners {
		fn(e.ID)
	}
	return nil
}

// ConfirmTarget resolves a pending conflict by keeping the mapping for
// keepOld and dropping the other claimants for that target.
func (s *Store) ConfirmTarget(target, keepOld string) {
	normTarget := Normalize(target)
	keepKey := Normalize(keepOld)
	for key, e := range s.entries {
		if key != keepKey && Normalize(e.New) == normTarget {
			delete(s.entries, key)
		}
	}
	filtered := s.pending[:0]
	for _, c := range s.pending {
		if Normalize(c.Target) != normTarget {
			filtered = append(filtered, c)
		}
	}
	s.pending = filtered
}

func (s *Store) addPending(c Conflict) {
	for _, existing := range s.pending {
		if Normalize(existing.Target) == Normalize(c.Target) {
			return
		}
	}
	sort.Strings(c.Olds)
	s.pending = append(s.pending, c)
}

// Get returns the mapping whose old path matches rawLink as seen from
// pagePath, or nil when unmapped.
func (s *Store) Get(rawLink, pagePath string) *Entry {
	key := Resolve(rawLink, pagePath)
	if key == "" {
		return nil
	}
	if e, ok := s.entries[key]; ok {
		return e
	}
	return nil
}

// Pending returns conflicts awaiting confirmation.
func (s *Store) Pending() []Conflict {
	out := make([]Conflict, len(s.pending))
	copy(out, s.pending)
	return out
}

// Entries returns all applied mappings sorted by ID.
func (s *Store) Entries() []Entry {
	out := make([]Entry, 0, len(s.entries))
	for _, e := range s.entries {
		out = append(out, *e)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
