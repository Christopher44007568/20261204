package perm

import (
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"time"
)

// API wires the Store and Gateway to HTTP routes.
type API struct {
	Store   *Store
	Gateway *Gateway
}

// NewAPI constructs an API with a default gateway bound to the store.
func NewAPI(st *Store) *API {
	return &API{Store: st, Gateway: NewGateway(st)}
}

type errorBody struct {
	Error  string `json:"error"`
	Code   string `json:"code,omitempty"`
	Reason string `json:"reason,omitempty"`
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

func writeAPIError(w http.ResponseWriter, status int, code string, err error) {
	writeJSON(w, status, errorBody{Error: err.Error(), Code: code, Reason: err.Error()})
}

// mapDomainError maps sentinel domain errors to HTTP status codes.
func mapDomainError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		writeAPIError(w, http.StatusNotFound, "not_found", err)
	case errors.Is(err, ErrUndeclared):
		writeAPIError(w, http.StatusBadRequest, "capability_not_declared", err)
	case errors.Is(err, ErrInvalidDecision), errors.Is(err, ErrInvalidCapability), errors.Is(err, ErrBadBundle):
		writeAPIError(w, http.StatusBadRequest, "invalid_request", err)
	default:
		log.Printf("api: internal error: %v", err)
		writeAPIError(w, http.StatusInternalServerError, "internal", err)
	}
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 8<<20))
	if err := dec.Decode(dst); err != nil {
		return err
	}
	return nil
}

// statusRecorder captures the status code for access logging.
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

func logging(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		defer func() {
			if rec := recover(); rec != nil {
				log.Printf("api: panic on %s %s: %v", r.Method, r.URL.Path, rec)
				writeAPIError(w, http.StatusInternalServerError, "panic", errors.New("internal panic"))
			}
			log.Printf("%s %s -> %d (%s)", r.Method, r.URL.RequestURI(), rec.status, time.Since(start).Round(time.Millisecond))
		}()
		next.ServeHTTP(rec, r)
	})
}

// Handler builds the full HTTP handler. webFS, when non-nil, is rooted at the
// directory containing index.html / plugin.html and is served at /.
func (a *API) Handler(webFS http.FileSystem) http.Handler {
	mux := http.NewServeMux()

	mux.HandleFunc("GET /api/health", a.handleHealth)
	mux.HandleFunc("GET /api/state", a.handleState)
	mux.HandleFunc("GET /api/capabilities", a.handleCapabilities)
	mux.HandleFunc("GET /api/host", a.handleHost)
	mux.HandleFunc("GET /api/matrix", a.handleMatrix)
	mux.HandleFunc("GET /api/plugins", a.handleListPlugins)
	mux.HandleFunc("GET /api/plugins/{id}", a.handleGetPlugin)
	mux.HandleFunc("POST /api/plugins/{id}/rebuild", a.handleRebuild)
	mux.HandleFunc("GET /api/plugins/{id}/builds", a.handleBuilds)
	mux.HandleFunc("PUT /api/plugins/{id}/permissions/{cap}", a.handleSetPermission)
	mux.HandleFunc("POST /api/plugins/{id}/permissions/{cap}/revoke", a.handleRevoke)
	mux.HandleFunc("DELETE /api/plugins/{id}/permissions/{cap}", a.handleClearPermission)
	mux.HandleFunc("POST /api/plugins/{id}/capabilities/{cap}/invoke", a.handleInvoke)
	mux.HandleFunc("GET /api/runtime/downloads/{id}", a.handleDownload)
	mux.HandleFunc("GET /api/runtime/messages", a.handleMessages)
	mux.HandleFunc("GET /api/review-items", a.handleListReviews)
	mux.HandleFunc("GET /api/review-items/{id}", a.handleGetReview)
	mux.HandleFunc("POST /api/review-items/{id}/resolve", a.handleResolveReview)
	mux.HandleFunc("POST /api/review-items/{id}/dismiss", a.handleDismissReview)
	mux.HandleFunc("GET /api/locate", a.handleLocate)
	mux.HandleFunc("GET /api/config/export", a.handleExport)
	mux.HandleFunc("POST /api/config/import", a.handleImport)

	if webFS != nil {
		mux.Handle("GET /", http.FileServer(webFS))
	}
	return logging(mux)
}

func (a *API) handleHealth(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"status":   "ok",
		"service":  "iframe-plugin-perm",
		"revision": a.Store.Revision(),
		"time":     time.Now().UTC(),
	})
}

func (a *API) handleState(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Store.State())
}

func (a *API) handleCapabilities(w http.ResponseWriter, r *http.Request) {
	labels := map[string]string{}
	descs := map[string]string{}
	for _, c := range AllCapabilities {
		labels[string(c)] = CapabilityLabels[c]
		descs[string(c)] = CapabilityDescriptions[c]
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"capabilities": AllCapabilities,
		"labels":       labels,
		"descriptions": descs,
		"sources":      []Source{SourceDefault, SourceInherited, SourceExplicit, SourceUndeclared},
		"sourceLabels": SourceLabels,
	})
}

func (a *API) handleHost(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Store.Host())
}

func (a *API) handleMatrix(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Store.Matrix())
}

func (a *API) handleListPlugins(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"plugins": a.Store.ListPlugins()})
}

func (a *API) handleGetPlugin(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, ok := a.Store.GetPlugin(id)
	if !ok {
		writeAPIError(w, http.StatusNotFound, "not_found", ErrNotFound)
		return
	}
	matrix := a.Store.Matrix()
	cells := []Cell{}
	for _, c := range matrix.Cells {
		if c.PluginID == id {
			cells = append(cells, c)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"plugin": p, "cells": cells})
}

func (a *API) handleRebuild(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	p, archived, err := a.Store.Rebuild(id)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	builds, _ := a.Store.Builds(id)
	writeJSON(w, http.StatusOK, map[string]any{
		"plugin":            p,
		"archivedOverrides": archived,
		"message":           "插件已重建：新构建身份不继承旧授权，旧显式规则已归档",
		"builds":            builds,
		"revision":          a.Store.Revision(),
	})
}

func (a *API) handleBuilds(w http.ResponseWriter, r *http.Request) {
	builds, err := a.Store.Builds(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"builds": builds})
}

func capabilityFromPath(w http.ResponseWriter, r *http.Request) (Capability, bool) {
	cap := Capability(r.PathValue("cap"))
	if !validCapability(cap) {
		writeAPIError(w, http.StatusBadRequest, "unknown_capability", fmt.Errorf("未知能力 %q", r.PathValue("cap")))
		return "", false
	}
	return cap, true
}
