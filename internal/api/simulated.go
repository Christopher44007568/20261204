package api

import (
	"context"
	"strings"
	"time"
)

// SimulatedUpstream is deterministic and needs no external service.
// Behaviour is selected from the request id so tests and the demo page
// can force specific failure modes.
type SimulatedUpstream struct{}

func (SimulatedUpstream) Name() string { return "simulated-scanner" }

func (SimulatedUpstream) Check(ctx context.Context, requestID string) error {
	delay := 25 * time.Millisecond
	var timer *time.Timer

	switch {
	case strings.Contains(requestID, "upstream-timeout"):
		delay = 5 * time.Second
	case strings.Contains(requestID, "upstream-slow"):
		delay = 400 * time.Millisecond
	case strings.Contains(requestID, "upstream-fail"):
		return &UpstreamStatusError{Upstream: "simulated-scanner", Status: 503}
	}

	timer = time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return &TimeoutError{
			Upstream: "simulated-scanner",
			Elapsed:  delay,
			Budget:   deadlineBudget(ctx),
		}
	case <-timer.C:
		return nil
	}
}

func deadlineBudget(ctx context.Context) time.Duration {
	if dl, ok := ctx.Deadline(); ok {
		return time.Until(dl)
	}
	return 0
}
