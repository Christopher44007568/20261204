// Package preview serves the rewritten overlay on a loopback-only HTTP
// server so link jumps can be verified in isolation. It never writes to
// the pack and never creates files; unmapped links are shown on a
// manifest page.
package preview

import (
	"fmt"
	"html"
	"net"
	"net/http"
	"sort"
	"strings"

	"linkrewriter/internal/engine"
	"linkrewriter/internal/mapping"
	"linkrewriter/internal/pack"
)

// Server is an isolated preview of the rewrite overlay.
type Server struct {
	engine *engine.Engine
	pack   *pack.Pack
	report *engine.Report
	ln     net.Listener
	mux    *http.ServeMux
}

// New binds a preview server to an ephemeral loopback port. Binding to
// 127.0.0.1 guarantees isolation from external networks.
func New(eng *engine.Engine, p *pack.Pack, report *engine.Report) (*Server, error) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return nil, fmt.Errorf("preview: %w", err)
	}
	s := &Server{engine: eng, pack: p, report: report, ln: ln, mux: http.NewServeMux()}
	s.routes()
	return s, nil
}

// URL is the loopback base URL of the preview.
func (s *Server) URL() string { return "http://" + s.ln.Addr().String() }

// Start serves in the background.
func (s *Server) Start() { go func() { _ = http.Serve(s.ln, s.mux) }() }

// Close shuts the preview down.
func (s *Server) Close() error { return s.ln.Close() }

func (s *Server) routes() {
	s.mux.HandleFunc("/__manifest", s.handleManifest)
	s.mux.HandleFunc("/__check", s.handleCheck)
	s.mux.HandleFunc("/", s.handleFile)
}

// handleFile serves rewritten pages from the overlay and other assets
// read-only from the pack. Missing targets return 404; nothing is ever
// created or overwritten.
func (s *Server) handleFile(w http.ResponseWriter, r *http.Request) {
	rel := strings.TrimPrefix(r.URL.Path, "/")
	if rel == "" {
		s.handleIndex(w, r)
		return
	}
	if content := s.engine.Overlay(rel); content != nil {
		serveContent(w, rel, content)
		return
	}
	if s.pack.Exists(rel) {
		data, err := s.pack.Read(rel)
		if err != nil {
			http.Error(w, err.Error(), http.StatusInternalServerError)
			return
		}
		serveContent(w, rel, data)
		return
	}
	http.NotFound(w, r)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("<html><body><h1>preview index</h1><ul>")
	for _, p := range s.engine.OverlayPaths() {
		b.WriteString(`<li><a href="/` + html.EscapeString(p) + `">` + html.EscapeString(p) + `</a></li>`)
	}
	b.WriteString(`</ul><p><a href="/__manifest">unmapped manifest</a> | <a href="/__check">link check</a></p></body></html>`)
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, b.String())
}

// handleManifest renders unmapped links for inspection. They are listed
// only; the preview never generates targets for them.
func (s *Server) handleManifest(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("<html><body><h1>unmapped links</h1><ul>")
	for _, u := range s.report.Unmapped {
		b.WriteString("<li>" + html.EscapeString(u.Page) + " &rarr; " +
			html.EscapeString(u.Raw) + " (" + html.EscapeString(u.Reason) + ")</li>")
	}
	b.WriteString("</ul><h1>pending conflicts</h1><ul>")
	for _, c := range s.report.Conflicts {
		b.WriteString("<li>" + html.EscapeString(c.Target) + ": " +
			html.EscapeString(strings.Join(c.Olds, ", ")) + "</li>")
	}
	b.WriteString("</ul></body></html>")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, b.String())
}

// CheckResult is the outcome of verifying one link jump.
type CheckResult struct {
	Page   string `json:"page"`
	Target string `json:"target"`
	OK     bool   `json:"ok"`
	Note   string `json:"note,omitempty"`
}

// Check verifies every internal link in the overlay resolves to either
// rewritten overlay content or an existing pack item. External links are
// reported as skipped, never fetched.
func (s *Server) Check() []CheckResult {
	var out []CheckResult
	for _, pagePath := range s.engine.OverlayPaths() {
		content := s.engine.Overlay(pagePath)
		for _, l := range pack.ExtractLinks(pagePath, content) {
			if l.External {
				out = append(out, CheckResult{Page: pagePath, Target: l.Raw, OK: true, Note: "external: skipped"})
				continue
			}
			target := mapping.Resolve(l.Raw, pagePath)
			ok := s.engine.Overlay(target) != nil || s.pack.Exists(target)
			note := ""
			if !ok {
				note = "unresolved"
			}
			out = append(out, CheckResult{Page: pagePath, Target: l.Raw, OK: ok, Note: note})
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Page != out[j].Page {
			return out[i].Page < out[j].Page
		}
		return out[i].Target < out[j].Target
	})
	return out
}

func (s *Server) handleCheck(w http.ResponseWriter, r *http.Request) {
	var b strings.Builder
	b.WriteString("<html><body><h1>link check</h1><ul>")
	for _, c := range s.Check() {
		status := "ok"
		if !c.OK {
			status = "BROKEN"
		}
		b.WriteString("<li>" + html.EscapeString(c.Page) + " &rarr; " +
			html.EscapeString(c.Target) + " [" + status + "] " + html.EscapeString(c.Note) + "</li>")
	}
	b.WriteString("</ul></body></html>")
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	fmt.Fprint(w, b.String())
}

func serveContent(w http.ResponseWriter, rel string, data []byte) {
	switch {
	case strings.HasSuffix(rel, ".html"), strings.HasSuffix(rel, ".htm"):
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	case strings.HasSuffix(rel, ".md"):
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	case strings.HasSuffix(rel, ".png"):
		w.Header().Set("Content-Type", "image/png")
	case strings.HasSuffix(rel, ".svg"):
		w.Header().Set("Content-Type", "image/svg+xml")
	}
	_, _ = w.Write(data)
}
