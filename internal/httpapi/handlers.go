package httpapi

import (
	"net/http"

	"a11yremediation/internal/remediation"
)

func (s *Server) handleCreateFinding(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req findingRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	finding, err := s.svc.AddFinding(remediation.Finding{
		Page:     req.Page,
		Severity: remediation.Severity(req.Severity),
		WCAG:     req.WCAG,
		Title:    req.Title,
	})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, finding)
}

func (s *Server) handleListFindings(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.svc.ListFindings())
}

func (s *Server) handleGroups(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	writeJSON(w, http.StatusOK, s.svc.GroupedFindings())
}

func (s *Server) handleCreatePlan(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req planRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	phases := make([]remediation.Severity, 0, len(req.Phases))
	for _, phase := range req.Phases {
		phases = append(phases, remediation.Severity(phase))
	}
	plan, err := s.svc.CreatePlan(remediation.CreatePlanInput{Name: req.Name, Phases: phases})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, toPlanResponse(plan))
}

func (s *Server) handleListPlans(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	plans := s.svc.ListPlans()
	out := make([]planResponse, 0, len(plans))
	for _, plan := range plans {
		out = append(out, toPlanResponse(plan))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) handleGetPlan(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	plan, err := s.svc.GetPlan(r.PathValue("id"))
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, toPlanResponse(plan))
}

func (s *Server) handleAttach(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req attachRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	item, err := s.svc.AttachFinding(remediation.AttachFindingInput{
		PlanID:           r.PathValue("id"),
		FindingID:        req.FindingID,
		RequiredSteps:    req.RequiredSteps,
		RequiredEvidence: req.RequiredEvidence,
		ExpectedVersion:  req.ExpectedVersion,
	})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, item)
}

func (s *Server) handleAddStep(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req stepRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	step, err := s.svc.AddStep(r.PathValue("id"), r.PathValue("itemId"), req.Description, req.Owner, req.ExpectedVersion)
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, step)
}

func (s *Server) handleUpdateStep(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req stepRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	step, err := s.svc.UpdateStep(remediation.UpdateStepInput{
		PlanID:          r.PathValue("id"),
		ItemID:          r.PathValue("itemId"),
		StepID:          r.PathValue("stepId"),
		Description:     req.Description,
		Owner:           req.Owner,
		Done:            req.Done,
		ExpectedVersion: req.ExpectedVersion,
	})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, step)
}

func (s *Server) handleAddEvidence(w http.ResponseWriter, r *http.Request) {
	if !s.guard(w, r) {
		return
	}
	var req evidenceRequest
	if err := decode(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, "VALIDATION_ERROR", "invalid JSON: "+err.Error(), false)
		return
	}
	evidence, err := s.svc.AddEvidence(remediation.AddEvidenceInput{
		PlanID:          r.PathValue("id"),
		ItemID:          r.PathValue("itemId"),
		Kind:            req.Kind,
		Reference:       req.Reference,
		ExpectedVersion: req.ExpectedVersion,
	})
	if err != nil {
		mapDomainError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, evidence)
}
