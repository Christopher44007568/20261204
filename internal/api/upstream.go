package api

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Upstream abstracts the secondary check hop (for example an AV scanner).
// The simulated implementation lets the demo force latency and failures.
type Upstream interface {
	Check(ctx context.Context, requestID string) error
	Name() string
}

// HTTPUpstream calls a real HTTP endpoint with the request deadline.
type HTTPUpstream struct {
	Name_   string
	URL     string
	Client  *http.Client
	Timeout time.Duration
}

func (h HTTPUpstream) Name() string { return h.Name_ }

func (h HTTPUpstream) Check(ctx context.Context, requestID string) error {
	timeout := h.Timeout
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, h.URL+"?requestId="+requestID, nil)
	if err != nil {
		return err
	}
	start := time.Now()
	resp, err := h.Client.Do(req)
	if err != nil {
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			return &TimeoutError{Upstream: h.Name_, Elapsed: time.Since(start), Budget: timeout}
		}
		return &UnreachableError{Upstream: h.Name_, Cause: err}
	}
	defer resp.Body.Close()
	if resp.StatusCode >= 500 {
		return &UpstreamStatusError{Upstream: h.Name_, Status: resp.StatusCode}
	}
	return nil
}

// TimeoutError marks a deadline breach on a named upstream hop.
type TimeoutError struct {
	Upstream string
	Elapsed  time.Duration
	Budget   time.Duration
}

func (e *TimeoutError) Error() string {
	return "upstream " + e.Upstream + " timed out after " + e.Elapsed.String()
}

// UnreachableError marks a connection-level failure.
type UnreachableError struct {
	Upstream string
	Cause    error
}

func (e *UnreachableError) Error() string {
	return "upstream " + e.Upstream + " unreachable: " + e.Cause.Error()
}

// UpstreamStatusError marks a non-success HTTP status.
type UpstreamStatusError struct {
	Upstream string
	Status   int
}

func (e *UpstreamStatusError) Error() string {
	return "upstream " + e.Upstream + " returned status " + http.StatusText(e.Status)
}
