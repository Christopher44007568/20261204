package gallery

import (
	"fmt"
	"net/http"
	"strings"
	"time"
)

var faultCatalog = []FaultSpec{
	{ID: "ok", Label: "Normal reply", Description: "Return a well-formed 200 response for comparison.", HTTPStatus: 200},
	{ID: "http_503", Label: "Service unavailable", Description: "Return a structured 503 error body.", HTTPStatus: 503},
	{ID: "malformed_json", Label: "Malformed JSON", Description: "Return 200 with a truncated, invalid JSON body.", HTTPStatus: 200},
	{ID: "empty_204", Label: "Empty reply", Description: "Return 204 with no useful body.", HTTPStatus: 204},
	{ID: "conflict_409", Label: "State conflict", Description: "Return a 409 while preserving instance state.", HTTPStatus: 409},
	{ID: "not_found_404", Label: "Late 404", Description: "Return a 404 that clients must treat as a fault, not a deletion.", HTTPStatus: 404},
	{ID: "panic_500", Label: "Recovered panic", Description: "Panic inside the Go handler; middleware recovers and serves a 500.", HTTPStatus: 500, Recovered: true},
	{ID: "delay_ok", Label: "Delayed reply", Description: "Wait, then reply. Close the item while waiting and the browser must ignore the late reply.", HTTPStatus: 200},
}

func (a *App) handleFaultCatalog(w http.ResponseWriter, r *http.Request) {
	a.writeJSON(w, http.StatusOK, map[string]any{
		"faults": faultCatalog,
		"evidenceContract": map[string]string{
			"requestHeader":  "Every API response carries X-Request-ID.",
			"evidenceRoute":  "GET /api/evidence?instanceId=... returns server-side request and fault records.",
			"ignoredReplies": "POST /api/evidence/ignored records client-side stale replies that were deliberately ignored.",
		},
	})
}

func (a *App) handleFault(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Mode    string `json:"mode"`
		DelayMS int    `json:"delayMs"`
	}
	if err := decodeJSON(r, &body); err != nil {
		a.writeError(w, r, http.StatusBadRequest, "invalid_json", err.Error(), nil)
		return
	}
	mode := strings.TrimSpace(body.Mode)
	if mode == "" {
		mode = "http_503"
	}
	spec, ok := findFault(mode)
	if !ok {
		a.writeError(w, r, http.StatusUnprocessableEntity, "unknown_fault", "unknown fault mode: "+mode, nil)
		return
	}
	instanceID := r.PathValue("id")
	if _, exists := a.store.Get(instanceID); !exists {
		a.writeError(w, r, http.StatusNotFound, "instance_not_found", "instance no longer exists", nil)
		return
	}
	a.store.AddFaultStat(instanceID)

	delay := body.DelayMS
	if mode == "delay_ok" && delay <= 0 {
		delay = 1600
	}
	if delay > 8000 {
		delay = 8000
	}
	if delay > 0 {
		time.Sleep(time.Duration(delay) * time.Millisecond)
	}

	a.store.AddEvidence(Evidence{
		RequestID: requestID(r), Time: time.Now().UTC(), Kind: "fault",
		InstanceID: instanceID, Fault: mode, Code: spec.ID,
		Detail: fmt.Sprintf("intentional fault mode %s", mode),
	})

	switch mode {
	case "malformed_json":
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.Header().Set("X-Gallery-Fault", mode)
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write([]byte(`{"ok":true,"fault":"malformed_json","proof":`))
	case "empty_204":
		w.Header().Set("X-Gallery-Fault", mode)
		w.WriteHeader(http.StatusNoContent)
	case "panic_500":
		panic("intentional fault-lab panic for instance " + instanceID)
	case "http_503":
		w.Header().Set("X-Gallery-Fault", mode)
		a.writeError(w, r, http.StatusServiceUnavailable, "fault_lab_unavailable", "the instance fault lab returned 503", nil)
	case "conflict_409":
		w.Header().Set("X-Gallery-Fault", mode)
		a.writeError(w, r, http.StatusConflict, "fault_lab_conflict", "the instance fault lab returned 409", nil)
	case "not_found_404":
		w.Header().Set("X-Gallery-Fault", mode)
		a.writeError(w, r, http.StatusNotFound, "fault_lab_not_found", "the instance fault lab returned 404", nil)
	default:
		w.Header().Set("X-Gallery-Fault", mode)
		a.writeJSON(w, http.StatusOK, map[string]any{
			"ok": true, "fault": mode, "instanceId": instanceID,
			"requestId": requestID(r), "note": "well-formed response for comparison",
		})
	}
}

func findFault(id string) (FaultSpec, bool) {
	for _, spec := range faultCatalog {
		if spec.ID == id {
			return spec, true
		}
	}
	return FaultSpec{}, false
}
