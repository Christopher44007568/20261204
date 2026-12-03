package httpapi

import (
	"net/http"

	"a11yremediation/internal/remediation"
)

func (s *Server) handleReview(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req reviewRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	item, err := s.svc.ReviewItem(remediation.ReviewInput{
		PlanID:          r.PathValue("id"),
		ItemID:          r.PathValue("itemId"),
		Reviewer:        req.Reviewer,
		Passed:          req.Passed,
		Comment:         req.Comment,
		ExpectedVersion: req.ExpectedVersion,
	})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, item)
}

func (s *Server) handlePhaseReview(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req reviewRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	if err := s.svc.PhaseReview(r.PathValue("id"), req.Reviewer, req.Results, req.ExpectedVersion); err != nil {
		mapDomainError(w, err)
		return
	}
	plan, err := s.svc.GetPlan(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPlanResponse(plan))
}

func (s *Server) handleAdvance(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req closeRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	if err := s.svc.AdvancePhase(r.PathValue("id"), req.ExpectedVersion); err != nil {
		mapDomainError(w, err)
		return
	}
	plan, err := s.svc.GetPlan(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPlanResponse(plan))
}

func (s *Server) handleClose(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req closeRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	plan, err := s.svc.ClosePlan(r.PathValue("id"), req.ExpectedVersion)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPlanResponse(plan))
}

func (s *Server) handleRemoveEvidence(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	affected, err := s.svc.RemoveEvidence(r.PathValue("evidenceId"), 0)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"affectedItems": affected, "status": "pending_review"})
}

func (s *Server) handleHistory(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	history, err := s.svc.History(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, history)
}
