package api

import (
	"net/http"

	"l10nsignoff/internal/l10n"
)

func (s *Server) routes() {
	s.mux.HandleFunc("POST /api/sources", s.upsertSource)
	s.mux.HandleFunc("POST /api/sources/batch", s.upsertSources)
	s.mux.HandleFunc("GET /api/sources", s.listSources)
	s.mux.HandleFunc("POST /api/languages/{lang}/steps", s.configureSteps)
	s.mux.HandleFunc("POST /api/translations/{lang}", s.upsertTranslation)
	s.mux.HandleFunc("PUT /api/glossaries/{lang}", s.updateGlossary)
	s.mux.HandleFunc("GET /api/glossaries/{lang}/violations", s.violations)
	s.mux.HandleFunc("POST /api/reviews/{lang}/{step}", s.approveStep)
	s.mux.HandleFunc("POST /api/signoffs/{lang}", s.signOff)
	s.mux.HandleFunc("POST /api/signoffs/{lang}/rollback", s.rollback)
	s.mux.HandleFunc("GET /api/languages/{lang}/status", s.status)
	s.mux.HandleFunc("GET /api/publish/readiness", s.readiness)
	s.mux.HandleFunc("GET /api/snapshot", s.snapshot)
	s.mux.HandleFunc("POST /api/restore", s.restore)
}

type sourceReq struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

func (s *Server) upsertSource(w http.ResponseWriter, r *http.Request) {
	if s.maybeFail(w, "POST /api/sources") {
		return
	}
	var req sourceReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	rep, err := s.store.UpsertSource(req.Key, req.Text)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) upsertSources(w http.ResponseWriter, r *http.Request) {
	var items map[string]string
	if err := decode(r, &items); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	rep, err := s.store.UpsertSources(items)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, rep)
}

func (s *Server) listSources(w http.ResponseWriter, r *http.Request) {
	keys := s.store.SourceKeys()
	out := make([]l10n.SourceText, 0, len(keys))
	for _, k := range keys {
		if v, ok := s.store.Source(k); ok {
			out = append(out, v)
		}
	}
	writeJSON(w, http.StatusOK, out)
}

type stepsReq struct {
	Steps []string `json:"steps"`
}

func (s *Server) configureSteps(w http.ResponseWriter, r *http.Request) {
	var req stepsReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	if err := s.store.ConfigureSteps(r.PathValue("lang"), req.Steps); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]string{"status": "configured"})
}

type translationReq struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

func (s *Server) upsertTranslation(w http.ResponseWriter, r *http.Request) {
	var req translationReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	if err := s.store.UpsertTranslation(r.PathValue("lang"), req.Key, req.Text); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "stored"})
}

type glossaryReq struct {
	Rules []l10n.TermRule `json:"rules"`
}

func (s *Server) updateGlossary(w http.ResponseWriter, r *http.Request) {
	var req glossaryReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	violations, err := s.store.UpdateGlossary(r.PathValue("lang"), req.Rules)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"violations": violations})
}

func (s *Server) violations(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.TermViolations(r.PathValue("lang")))
}

type approveReq struct {
	By string `json:"by"`
}

func (s *Server) approveStep(w http.ResponseWriter, r *http.Request) {
	var req approveReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	if err := s.store.ApproveStep(r.PathValue("lang"), r.PathValue("step"), req.By); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "approved"})
}

type signOffReq struct {
	By string `json:"by"`
}

func (s *Server) signOff(w http.ResponseWriter, r *http.Request) {
	if s.maybeFail(w, "POST /api/signoffs") {
		return
	}
	var req signOffReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	so, err := s.store.SignOff(r.PathValue("lang"), req.By)
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, so)
}

func (s *Server) rollback(w http.ResponseWriter, r *http.Request) {
	if err := s.store.Rollback(r.PathValue("lang")); err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": "rolled back"})
}

func (s *Server) status(w http.ResponseWriter, r *http.Request) {
	st, err := s.store.Status(r.PathValue("lang"))
	if err != nil {
		writeErr(w, err)
		return
	}
	writeJSON(w, http.StatusOK, st)
}

func (s *Server) readiness(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.PublishReadiness())
}

func (s *Server) snapshot(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, s.store.Snapshot())
}

type restoreReq struct {
	Snapshot l10n.Snapshot      `json:"snapshot"`
	Filter   l10n.RestoreFilter `json:"filter"`
}

func (s *Server) restore(w http.ResponseWriter, r *http.Request) {
	var req restoreReq
	if err := decode(r, &req); err != nil {
		writeErr(w, &l10n.ValidationError{Msg: "invalid request body: " + err.Error()})
		return
	}
	rep := s.store.Restore(req.Snapshot, req.Filter)
	writeJSON(w, http.StatusOK, rep)
}
