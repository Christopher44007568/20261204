package httpapi

import (
	"fmt"
	"net/http"
	"sync/atomic"
	"time"

	"pubcheck/internal/store"
)

type API struct {
	store      *store.Store
	clock      func() time.Time
	requestSeq atomic.Uint64
	staticDir  string
}

func New(st *store.Store, clock func() time.Time, staticDir string) *API {
	if clock == nil {
		clock = time.Now
	}
	return &API{store: st, clock: clock, staticDir: staticDir}
}

func (api *API) nextRequestID() string {
	seq := api.requestSeq.Add(1)
	return fmt.Sprintf("req-%04d", seq)
}

func (api *API) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", api.handleHealth)
	mux.HandleFunc("POST /api/documents", api.handleCreateDocument)
	mux.HandleFunc("GET /api/documents/{id}", api.handleGetDocument)
	mux.HandleFunc("GET /api/documents", api.handleListDocuments)
	mux.HandleFunc("POST /api/documents/{id}/blocks/{blockId}", api.handleUpdateBlock)
	mux.HandleFunc("PUT /api/documents/{id}/release-note", api.handleUpdateReleaseNote)
	mux.HandleFunc("POST /api/documents/{id}/checks/{checkType}", api.handleRunCheck)
	mux.HandleFunc("POST /api/documents/{id}/checks/{checkId}/confirm", api.handleConfirm)
	mux.HandleFunc("POST /api/documents/{id}/packages", api.handleBuildPackage)
	mux.HandleFunc("POST /api/documents/{id}/packages/{packageId}/export", api.handleExport)
	mux.HandleFunc("POST /api/batch", api.handleBatch)
	mux.Handle("GET /", http.FileServer(http.Dir(api.staticDir)))
	return mux
}

func (api *API) handleHealth(w http.ResponseWriter, _ *http.Request) {
	api.ok(w, map[string]string{"status": "up"})
}
