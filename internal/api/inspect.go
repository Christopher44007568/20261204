package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"time"

	"sandbox-download-gateway/internal/policy"
)

// InspectRequest mirrors policy.Metadata on the wire.
type InspectRequest struct {
	RequestID   string `json:"requestId"`
	SandboxID   string `json:"sandboxId"`
	Origin      string `json:"origin"`
	Filename    string `json:"filename"`
	MIME        string `json:"mime"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256,omitempty"`
	ExpectedSHA string `json:"expectedSha256,omitempty"`
}

// InspectResponse is returned when the request is structurally accepted.
type InspectResponse struct {
	OK          bool            `json:"ok"`
	RequestID   string          `json:"requestId"`
	Decision    policy.Decision `json:"decision"`
	Upstream    string          `json:"upstream"`
	DurationMS  int64           `json:"durationMs"`
	ServiceTime string          `json:"serviceTime"`
}

// InspectHandler runs policy checks, then the upstream check hop.
type InspectHandler struct {
	Policy        policy.Config
	Upstream      Upstream
	UpstreamLimit time.Duration
}

func (h InspectHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	if r.Method != http.MethodPost {
		writeFailure(w, http.StatusMethodNotAllowed, FailureResponse{
			OK: false, Code: CodeBadRequest, Message: "use POST",
			Timeout: false, Retryable: false,
		})
		return
	}

	var req InspectRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		writeFailure(w, http.StatusBadRequest, FailureResponse{
			OK: false, Code: CodeBadRequest,
			Message: "invalid JSON body: " + err.Error(),
			Timeout: false, Retryable: false,
			DurationMS: time.Since(start).Milliseconds(),
		})
		return
	}

	md := policy.Metadata{
		RequestID: req.RequestID, SandboxID: req.SandboxID,
		Origin: req.Origin, Filename: req.Filename, MIME: req.MIME,
		Size: req.Size, SHA256: req.SHA256, ExpectedSHA: req.ExpectedSHA,
	}
	decision, err := policy.Evaluate(h.Policy, md)
	if err != nil {
		writeFailure(w, http.StatusBadRequest, FailureResponse{
			OK: false, Code: CodeBadRequest, Message: err.Error(),
			RequestID: req.RequestID, Timeout: false, Retryable: false,
			DurationMS: time.Since(start).Milliseconds(),
		})
		return
	}
	if !decision.Allowed {
		writeJSON(w, http.StatusOK, InspectResponse{
			OK: false, RequestID: req.RequestID, Decision: decision,
			Upstream:    h.Upstream.Name(),
			DurationMS:  time.Since(start).Milliseconds(),
			ServiceTime: time.Now().UTC().Format(time.RFC3339Nano),
		})
		return
	}

	ctx, cancel := contextWithLimit(r, h.UpstreamLimit)
	defer cancel()
	if err := h.Upstream.Check(ctx, req.RequestID); err != nil {
		h.writeUpstreamFailure(w, req.RequestID, start, err)
		return
	}

	writeJSON(w, http.StatusOK, InspectResponse{
		OK: true, RequestID: req.RequestID, Decision: decision,
		Upstream:    h.Upstream.Name(),
		DurationMS:  time.Since(start).Milliseconds(),
		ServiceTime: time.Now().UTC().Format(time.RFC3339Nano),
	})
}

func (h InspectHandler) writeUpstreamFailure(w http.ResponseWriter, requestID string, start time.Time, err error) {
	elapsed := time.Since(start)
	fr := FailureResponse{
		OK:         false,
		RequestID:  requestID,
		Upstream:   h.Upstream.Name(),
		ElapsedMS:  elapsed.Milliseconds(),
		ElapsedUS:  elapsed.Microseconds(),
		DurationMS: elapsed.Milliseconds(),
	}
	var timeoutErr *TimeoutError
	var unreachableErr *UnreachableError
	var statusErr *UpstreamStatusError
	switch {
	case errors.As(err, &timeoutErr):
		fr.Code = CodeTimeout
		fr.Timeout = true
		fr.Retryable = true
		fr.Message = timeoutErr.Error()
		writeFailure(w, http.StatusGatewayTimeout, fr)
	case errors.As(err, &unreachableErr):
		fr.Code = CodeUnreachable
		fr.Retryable = true
		fr.Message = unreachableErr.Error()
		writeFailure(w, http.StatusBadGateway, fr)
	case errors.As(err, &statusErr):
		fr.Code = CodeUpstream
		fr.Retryable = statusErr.Status >= 500
		fr.Message = statusErr.Error()
		writeFailure(w, http.StatusBadGateway, fr)
	default:
		fr.Code = CodeInternal
		fr.Retryable = false
		fr.Message = err.Error()
		writeFailure(w, http.StatusInternalServerError, fr)
	}
}
