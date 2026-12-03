package api

import (
	"context"
	"net/http"
	"time"
)

func contextWithLimit(r *http.Request, limit time.Duration) (context.Context, context.CancelFunc) {
	if limit <= 0 {
		return r.Context(), func() {}
	}
	return context.WithTimeout(r.Context(), limit)
}

// NewMux wires the data service HTTP routes.
func NewMux(inspect http.Handler) *http.ServeMux {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"ok": "true"})
	})
	mux.Handle("POST /api/v1/downloads/inspect", inspect)
	return mux
}
