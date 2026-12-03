package httpapi

import (
	"net/http"

	"museoloan/loan"
)

func (s *Server) addExhibit(w http.ResponseWriter, r *http.Request) {
	version, err := baseVersion(r)
	if err != nil {
		writeError(w, joinValidation(err))
		return
	}
	var dto exhibitDTO
	if err := decode(r, &dto); err != nil {
		writeError(w, err)
		return
	}
	app, err := s.svc.AddExhibit(r.PathValue("id"), version, toExhibit(dto))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) removeExhibit(w http.ResponseWriter, r *http.Request) {
	version, err := baseVersion(r)
	if err != nil {
		writeError(w, joinValidation(err))
		return
	}
	app, err := s.svc.RemoveExhibit(r.PathValue("id"), version, r.PathValue("exhibitId"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

type transportStageRequest struct {
	ExhibitID string `json:"exhibitId"`
	Mode      string `json:"mode"`
}

func (s *Server) stageTransport(w http.ResponseWriter, r *http.Request) {
	version, err := baseVersion(r)
	if err != nil {
		writeError(w, joinValidation(err))
		return
	}
	var req transportStageRequest
	if err := decode(r, &req); err != nil {
		writeError(w, err)
		return
	}
	draft, err := s.svc.StageTransportAddition(
		r.PathValue("id"), version, req.ExhibitID, loan.TransportMode(req.Mode))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, draft)
}

func (s *Server) commitDraft(w http.ResponseWriter, r *http.Request) {
	app, err := s.svc.CommitDraft(r.PathValue("id"), idempotencyKey(r))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, app)
}

func (s *Server) cancelDraft(w http.ResponseWriter, r *http.Request) {
	if err := s.svc.CancelDraft(r.PathValue("id")); err != nil {
		writeError(w, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

type submitResponse struct {
	Blocked bool               `json:"blocked"`
	App     *loan.Application  `json:"application,omitempty"`
	Task    *loan.RecoveryTask `json:"recoveryTask,omitempty"`
}

func (s *Server) submit(w http.ResponseWriter, r *http.Request) {
	version, err := baseVersion(r)
	if err != nil {
		writeError(w, joinValidation(err))
		return
	}
	result, err := s.svc.Submit(r.PathValue("id"), version, idempotencyKey(r))
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if result.Blocked() {
		// 202 Accepted: operation parked in the recoverable queue.
		status = http.StatusAccepted
	}
	writeJSON(w, status, submitResponse{Blocked: result.Blocked(), App: result.App, Task: result.Task})
}

func (s *Server) listRecovery(w http.ResponseWriter, r *http.Request) {
	tasks := s.svc.ListRecoveryTasks(r.PathValue("id"))
	writeJSON(w, http.StatusOK, map[string]any{"tasks": tasks})
}

func (s *Server) recoverTask(w http.ResponseWriter, r *http.Request) {
	result, err := s.svc.RecoverTask(r.PathValue("taskId"))
	if err != nil {
		writeError(w, err)
		return
	}
	status := http.StatusOK
	if result.Blocked() {
		status = http.StatusAccepted
	}
	writeJSON(w, status, submitResponse{Blocked: result.Blocked(), App: result.App, Task: result.Task})
}
