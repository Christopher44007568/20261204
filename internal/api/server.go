package api

import (
	"encoding/json"
	"errors"
	"net/http"

	"local-annotator/internal/store"
)

type Server struct {
	Store         *store.Store
	ManifestBytes []byte
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(true)
	_ = enc.Encode(v)
}

func writeError(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func (s *Server) Manifest(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_, _ = w.Write(s.ManifestBytes)
}

func (s *Server) ListExcerpts(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	sourceID := r.URL.Query().Get("sourceId")
	var items []store.Excerpt
	if sourceID != "" {
		items = s.Store.ListBySource(sourceID)
	} else {
		items = s.Store.List()
	}
	writeJSON(w, http.StatusOK, items)
}

type createRequest struct {
	Text        string        `json:"text"`
	TitlePath   string        `json:"titlePath"`
	SourceID    string        `json:"sourceId"`
	SourcePath  string        `json:"sourcePath"`
	SourceTitle string        `json:"sourceTitle"`
	Locator     store.Locator `json:"locator"`
	Note        string        `json:"note"`
}

func (s *Server) CreateExcerpt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 POST")
		return
	}
	var req createRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	if req.Text == "" {
		writeError(w, http.StatusBadRequest, "摘录文本不能为空")
		return
	}
	if req.SourceID == "" || req.SourcePath == "" {
		writeError(w, http.StatusBadRequest, "来源身份与来源路径不能为空")
		return
	}
	created, err := s.Store.Create(store.Excerpt{
		Text:        req.Text,
		TitlePath:   req.TitlePath,
		SourceID:    req.SourceID,
		SourcePath:  req.SourcePath,
		SourceTitle: req.SourceTitle,
		Locator:     req.Locator,
		Note:        req.Note,
	})
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, created)
}

type statusRequest struct {
	Status string `json:"status"`
}

func (s *Server) SetStatus(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 PATCH")
		return
	}
	id := r.PathValue("id")
	var req statusRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	updated, err := s.Store.SetStatus(id, req.Status)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "摘录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

type noteRequest struct {
	Note string `json:"note"`
}

func (s *Server) UpdateNote(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPatch {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 PATCH")
		return
	}
	id := r.PathValue("id")
	var req noteRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "请求体不是合法 JSON")
		return
	}
	updated, err := s.Store.UpdateNote(id, req.Note)
	if errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "摘录不存在")
		return
	}
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, updated)
}

func (s *Server) DeleteExcerpt(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodDelete {
		writeError(w, http.StatusMethodNotAllowed, "仅支持 DELETE")
		return
	}
	id := r.PathValue("id")
	if err := s.Store.Delete(id); errors.Is(err, store.ErrNotFound) {
		writeError(w, http.StatusNotFound, "摘录不存在")
		return
	} else if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
