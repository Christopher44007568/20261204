package gallery

import (
	"encoding/json"
	"net/http"
	"strings"
	"time"
)

func (a *App) routes() {
	a.mux.HandleFunc("GET /api/health", a.handleHealth)
	a.mux.HandleFunc("GET /api/plugins", a.handlePlugins)
	a.mux.HandleFunc("GET /api/plugins/{pluginId}", a.handlePlugin)

	a.mux.HandleFunc("GET /api/instances", a.handleListInstances)
	a.mux.HandleFunc("POST /api/instances", a.handleCreateInstance)
	a.mux.HandleFunc("GET /api/instances/{id}", a.handleGetInstance)
	a.mux.HandleFunc("POST /api/instances/{id}/pause", a.handlePause)
	a.mux.HandleFunc("POST /api/instances/{id}/resume", a.handleResume)
	a.mux.HandleFunc("POST /api/instances/{id}/close", a.handleClose)
	a.mux.HandleFunc("DELETE /api/instances/{id}", a.handleClose)
	a.mux.HandleFunc("POST /api/instances/{id}/rebuild", a.handleRebuild)
	a.mux.HandleFunc("POST /api/instances/{id}/messages", a.handleMessage)
	a.mux.HandleFunc("POST /api/instances/{id}/events", a.handleEvent)
	a.mux.HandleFunc("POST /api/instances/{id}/fault", a.handleFault)

	a.mux.HandleFunc("GET /api/evidence", a.handleEvidence)
	a.mux.HandleFunc("POST /api/evidence/ignored", a.handleIgnoredReply)
	a.mux.HandleFunc("GET /api/harness/faults", a.handleFaultCatalog)
	a.mux.HandleFunc("POST /api/harness/reset", a.handleReset)

	a.mux.HandleFunc("GET /api/", a.handleAPINotFound)
	a.mux.HandleFunc("POST /api/", a.handleAPINotFound)
	a.mux.HandleFunc("PATCH /api/", a.handleAPINotFound)
	a.mux.HandleFunc("DELETE /api/", a.handleAPINotFound)

	a.staticRoutes()
}

func (a *App) handleHealth(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]any{
		"ok": true, "service": "isolated-gallery", "time": time.Now().UTC(),
		"instances": len(a.store.List()), "requestId": requestID(r),
	})
}

func (a *App) handlePlugins(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]any{
		"plugins": a.store.Plugins(),
		"permissions": func() []Permission {
			out := make([]Permission, 0, len(permissionCatalog))
			for _, p := range permissionCatalog {
				out = append(out, p)
			}
			return out
		}(),
	})
}

func (a *App) handlePlugin(w http.ResponseWriter, r *http.Request) {
	id := strings.TrimSpace(r.PathValue("pluginId"))
	plugin, ok := a.store.Plugin(id)
	if !ok {
		a.writeError(w, r, http.StatusNotFound, "plugin_not_found", "plugin is not registered", nil)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"plugin": plugin})
}

func (a *App) handleListInstances(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]any{
		"instances": a.store.List(), "requestId": requestID(r),
	})
}

func (a *App) handleCreateInstance(w http.ResponseWriter, r *http.Request) {
	var in CreateInput
	if err := decodeJSON(r, &in); err != nil {
		a.writeError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	instance, err := a.store.Create(in)
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusCreated, map[string]any{"instance": instance, "requestId": requestID(r)})
}

func (a *App) handleGetInstance(w http.ResponseWriter, r *http.Request) {
	instance, ok := a.store.Get(r.PathValue("id"))
	if !ok {
		a.writeError(w, r, http.StatusNotFound, "instance_not_found", "instance no longer exists", nil)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"instance": instance, "requestId": requestID(r)})
}

func (a *App) handlePause(w http.ResponseWriter, r *http.Request) {
	instance, err := a.store.Pause(r.PathValue("id"))
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"instance": instance, "paused": true, "requestId": requestID(r)})
}

func (a *App) handleResume(w http.ResponseWriter, r *http.Request) {
	instance, err := a.store.Resume(r.PathValue("id"))
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"instance": instance, "paused": false, "requestId": requestID(r)})
}

func (a *App) handleClose(w http.ResponseWriter, r *http.Request) {
	instance, err := a.store.Close(r.PathValue("id"))
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	a.writeJSON(w, http.StatusOK, map[string]any{"instance": instance, "closed": true, "requestId": requestID(r)})
}

func (a *App) handleRebuild(w http.ResponseWriter, r *http.Request) {
	fresh, previous, err := a.store.Rebuild(r.PathValue("id"))
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	sameConfig := len(fresh.Permissions) == len(previous.Permissions) &&
		len(fresh.AllowedMessages) == len(previous.AllowedMessages) &&
		equalStringSlices(fresh.Permissions, previous.Permissions) &&
		equalStringSlices(fresh.AllowedMessages, previous.AllowedMessages)
	a.writeJSON(w, http.StatusOK, map[string]any{
		"instance": fresh, "previousId": previous.ID, "previousIdentity": previous.Identity,
		"sameConfiguration": sameConfig, "requestId": requestID(r),
	})
}

func (a *App) handleMessage(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeJSON(r, &body); err != nil {
		a.writeError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if strings.TrimSpace(body.Type) == "" {
		a.writeError(w, r, http.StatusBadRequest, "missing_message_type", "type is required", nil)
		return
	}
	instance, err := a.store.GateMessage(r.PathValue("id"), body.Type)
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	payload := body.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	a.writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted": true, "requestId": requestID(r), "instance": instance,
		"delivery": map[string]any{
			"instanceId": instance.ID, "generation": instance.Generation,
			"type": body.Type, "payload": payload,
		},
	})
}

func (a *App) handleEvent(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Type    string          `json:"type"`
		Payload json.RawMessage `json:"payload"`
	}
	if err := decodeJSON(r, &body); err != nil {
		a.writeError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if strings.TrimSpace(body.Type) == "" {
		a.writeError(w, r, http.StatusBadRequest, "missing_event_type", "type is required", nil)
		return
	}
	instance, err := a.store.GateEvent(r.PathValue("id"), body.Type)
	if err != nil {
		a.handleStoreError(w, r, err)
		return
	}
	payload := body.Payload
	if len(payload) == 0 {
		payload = json.RawMessage("null")
	}
	a.writeJSON(w, http.StatusAccepted, map[string]any{
		"accepted": true, "requestId": requestID(r), "instance": instance,
		"event": map[string]any{"type": body.Type, "payload": payload},
	})
}

func (a *App) handleEvidence(w http.ResponseWriter, r *http.Request) {
	instanceID := r.URL.Query().Get("instanceId")
	limit := queryInt(r, "limit", 80)
	a.writeJSON(w, http.StatusOK, map[string]any{
		"evidence": a.store.Evidence(instanceID, limit), "requestId": requestID(r),
	})
}

func (a *App) handleIgnoredReply(w http.ResponseWriter, r *http.Request) {
	var body struct {
		InstanceID string `json:"instanceId"`
		RequestID  string `json:"requestId"`
		Reason     string `json:"reason"`
	}
	if err := decodeJSON(r, &body); err != nil {
		a.writeError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	if strings.TrimSpace(body.InstanceID) == "" {
		a.writeError(w, r, http.StatusBadRequest, "missing_instance_id", "instanceId is required", nil)
		return
	}
	ev := a.store.AddIgnoredReply(body.InstanceID, body.RequestID, body.Reason)
	a.writeJSON(w, http.StatusAccepted, map[string]any{"evidence": ev, "ignored": true})
}

func (a *App) handleAPINotFound(w http.ResponseWriter, r *http.Request) {
	a.writeError(w, r, http.StatusNotFound, "route_not_found", "API route not found", nil)
}

func (a *App) handleReset(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Seed bool `json:"seed"`
	}
	_ = decodeJSON(r, &body)
	a.reset(body.Seed)
	a.writeJSON(w, http.StatusOK, map[string]any{
		"reset": true, "seeded": body.Seed, "instances": a.store.List(),
	})
}

func (a *App) reset(seed bool) {
	for _, instance := range a.store.List() {
		_, _ = a.store.Close(instance.ID)
	}
	if seed {
		a.store.seedDemo()
	}
}

func equalStringSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
