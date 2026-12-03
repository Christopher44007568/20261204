package httpapi

import (
	"time"

	"a11yremediation/internal/remediation"
)

// ErrorResponse 是统一错误响应，携带明确状态与可机读错误码。
type ErrorResponse struct {
	Error  string `json:"error"`
	Code   string `json:"code"`
	Status string `json:"status"`
	Retry  bool   `json:"retryable"`
	At     string `json:"at"`
}

type findingRequest struct {
	Page     string `json:"page"`
	Severity string `json:"severity"`
	WCAG     string `json:"wcag"`
	Title    string `json:"title"`
}

type planRequest struct {
	Name   string   `json:"name"`
	Phases []string `json:"phases"`
}

type attachRequest struct {
	FindingID        string `json:"findingId"`
	RequiredSteps    int    `json:"requiredSteps"`
	RequiredEvidence int    `json:"requiredEvidence"`
	ExpectedVersion  int    `json:"expectedVersion"`
}

type stepRequest struct {
	Description     string `json:"description"`
	Owner           string `json:"owner"`
	Done            bool   `json:"done"`
	ExpectedVersion int    `json:"expectedVersion"`
}

type evidenceRequest struct {
	Kind            string `json:"kind"`
	Reference       string `json:"reference"`
	ExpectedVersion int    `json:"expectedVersion"`
}

type reviewRequest struct {
	Reviewer        string          `json:"reviewer"`
	Passed          bool            `json:"passed"`
	Comment         string          `json:"comment"`
	Results         map[string]bool `json:"results"`
	ExpectedVersion int             `json:"expectedVersion"`
}

type closeRequest struct {
	ExpectedVersion int `json:"expectedVersion"`
}

type planResponse struct {
	ID           string                      `json:"id"`
	Name         string                      `json:"name"`
	Phases       []string                    `json:"phases"`
	CurrentPhase int                         `json:"currentPhase"`
	Status       string                      `json:"status"`
	Version      int                         `json:"version"`
	Items        []*remediation.PlanItem     `json:"items"`
	History      []remediation.HistoryEvent  `json:"history"`
	Groups       []remediation.FindingsGroup `json:"groups,omitempty"`
	UpdatedAt    time.Time                   `json:"updatedAt"`
}

func toPlanResponse(plan *remediation.Plan) planResponse {
	phases := make([]string, len(plan.Phases))
	for i, phase := range plan.Phases {
		phases[i] = string(phase)
	}
	return planResponse{
		ID:           plan.ID,
		Name:         plan.Name,
		Phases:       phases,
		CurrentPhase: plan.CurrentPhase,
		Status:       string(plan.Status),
		Version:      plan.Version,
		Items:        append([]*remediation.PlanItem(nil), plan.Items...),
		History:      append([]remediation.HistoryEvent(nil), plan.History...),
		UpdatedAt:    plan.UpdatedAt,
	}
}
