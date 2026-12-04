package api

import "net/http"

// Routes registers every mock API endpoint on mux.
func (h *Handler) Routes(mux *http.ServeMux) {
	mux.HandleFunc("POST /api/sandboxes", h.openSandbox)
	mux.HandleFunc("GET /api/sandboxes/{id}", h.getSandbox)
	mux.HandleFunc("POST /api/sandboxes/{id}/close", h.closeSandbox)
	mux.HandleFunc("POST /api/sandboxes/{id}/rebuild", h.rebuildSandbox)

	mux.HandleFunc("POST /api/tokens", h.issueToken)
	mux.HandleFunc("GET /api/tokens/{id}", h.getToken)

	mux.HandleFunc("POST /api/permissions/requests", h.submitRequest)
	mux.HandleFunc("GET /api/permissions/requests", h.listRequests)
	mux.HandleFunc("GET /api/permissions/requests/{id}", h.getRequest)
	mux.HandleFunc("POST /api/permissions/requests/{id}/grant", h.grantRequest)
	mux.HandleFunc("POST /api/permissions/requests/{id}/deny", h.denyRequest)
	mux.HandleFunc("POST /api/permissions/requests/expire", h.expireRequests)
	mux.HandleFunc("GET /api/permissions/grants", h.activeGrants)
	mux.HandleFunc("GET /api/permissions/history", h.history)

	mux.HandleFunc("POST /api/embed-group/runs", h.startRun)
	mux.HandleFunc("GET /api/embed-group/runs/{id}", h.getRun)
	mux.HandleFunc("POST /api/embed-group/runs/{id}/state", h.updateState)
	mux.HandleFunc("POST /api/embed-group/runs/{id}/finish", h.finishRun)
	mux.HandleFunc("POST /api/embed-group/runs/{id}/candidates", h.addCandidate)
	mux.HandleFunc("GET /api/embed-group/runs/{id}/candidates", h.listCandidates)

	mux.HandleFunc("POST /api/embed-group/drafts", h.createDraft)
	mux.HandleFunc("GET /api/embed-group/drafts", h.listDrafts)
	mux.HandleFunc("GET /api/embed-group/drafts/{id}", h.getDraft)
	mux.HandleFunc("POST /api/embed-group/drafts/{id}/continue", h.continueDraft)

	mux.HandleFunc("GET /api/embed-group/views", h.view)
}
