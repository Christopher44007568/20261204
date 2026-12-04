package perm

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Gateway runs plugin capability calls through a timeout boundary with exactly
// one replay of a timed-out attempt. The policy decision is supplied by the
// caller (the API handler) after consulting the Store; the gateway itself is
// the replay/exception machinery.
type Gateway struct {
	Store   *Store
	Timeout time.Duration
	// OpDelay is the simulated downstream latency for fault scripts.
	OpDelay time.Duration
}

// NewGateway creates a gateway with the default 120ms per-attempt timeout.
func NewGateway(st *Store) *Gateway {
	return &Gateway{Store: st, Timeout: defaultCallTimeout, OpDelay: opDelayOnTimeout}
}

// Invoke runs the permission-gated capability call and always returns a
// structured response. It never panics on plugin/downstream faults.
func (g *Gateway) Invoke(parent context.Context, pluginID string, cap Capability, req InvokeRequest) InvokeResponse {
	start := time.Now()
	resp := InvokeResponse{PluginID: pluginID, Capability: cap, Attempts: 0}

	p, ok := g.Store.GetPlugin(pluginID)
	if !ok {
		resp.Error = &InvokeError{Code: "plugin_not_found", Reason: fmt.Sprintf("插件 %q 不存在", pluginID), Attempts: 0, ReplayPolicy: ReplayPolicyName}
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp
	}
	resp.BuildID = p.BuildID

	cell, err := g.Store.Evaluate(pluginID, cap)
	if err != nil {
		resp.Error = &InvokeError{Code: "evaluation_failed", Reason: err.Error(), Attempts: 0, ReplayPolicy: ReplayPolicyName}
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp
	}
	resp.Effective = cell.Effective
	resp.Source = cell.Source

	if !cell.Declared {
		resp.Error = &InvokeError{
			Code:         "undeclared_capability",
			Reason:       cell.Reason,
			Source:       cell.Source,
			SourceRef:    cell.SourceRef,
			Attempts:     0,
			ReplayPolicy: ReplayPolicyName,
		}
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp
	}
	if cell.Effective != DecisionAllow {
		resp.Error = &InvokeError{
			Code:         "permission_denied",
			Reason:       fmt.Sprintf("权限已撤回或被策略拒绝：%s（来源：%s）", cell.Reason, cell.SourceLabel),
			Source:       cell.Source,
			SourceRef:    cell.SourceRef,
			Attempts:     0,
			ReplayPolicy: ReplayPolicyName,
		}
		resp.DurationMS = time.Since(start).Milliseconds()
		return resp
	}

	timeout := g.Timeout
	if req.TimeoutMS > 0 {
		timeout = time.Duration(req.TimeoutMS) * time.Millisecond
		if timeout < 20*time.Millisecond {
			timeout = 20 * time.Millisecond
		}
		if timeout > 2*time.Second {
			timeout = 2 * time.Second
		}
	}

	// Exactly one replay is allowed, and only for a timeout.
	var lastErr error
	var lastCode string
	var lastReason string
	for attempt := 1; attempt <= 2; attempt++ {
		resp.Attempts = attempt
		if attempt == 2 {
			resp.Replayed = true
		}
		ctx, cancel := context.WithTimeout(parent, timeout)
		result, callErr := g.runOnce(ctx, p, cap, req, attempt)
		cancel()

		if callErr == nil {
			resp.OK = true
			resp.Result = result
			resp.DurationMS = time.Since(start).Milliseconds()
			resp.Revision = g.Store.Revision()
			return resp
		}
		lastErr = callErr
		if errors.Is(callErr, context.DeadlineExceeded) {
			lastCode = "capability_timeout"
			lastReason = fmt.Sprintf("第 %d 次调用超过 %s 超时；已按策略重放一次", attempt, timeout)
			if attempt == 1 {
				continue // replay the timed-out call exactly once
			}
			lastReason = fmt.Sprintf("超时调用重放一次后仍超时（单次超时 %s，共 %d 次尝试）", timeout, attempt)
		} else if errors.Is(callErr, context.Canceled) {
			lastCode = "call_canceled"
			lastReason = "调用被取消：" + callErr.Error()
			break
		} else {
			lastCode = "capability_error"
			lastReason = "插件能力调用异常（非超时，不触发重放）：" + callErr.Error()
			break
		}
	}

	resp.Error = &InvokeError{
		Code:         lastCode,
		Reason:       lastReason,
		Source:       cell.Source,
		SourceRef:    cell.SourceRef,
		LastError:    lastErr.Error(),
		Attempts:     resp.Attempts,
		ReplayPolicy: ReplayPolicyName,
	}
	resp.DurationMS = time.Since(start).Milliseconds()
	resp.Revision = g.Store.Revision()
	return resp
}

// runOnce executes a single attempt, applying the requested fault script and
// otherwise performing the real capability side effect.
func (g *Gateway) runOnce(ctx context.Context, p Plugin, cap Capability, req InvokeRequest, attempt int) (RuntimeResult, error) {
	switch req.Fault {
	case "timeout_always":
		// Every attempt overruns the deadline.
		select {
		case <-time.After(g.OpDelay):
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		return g.Store.ExecuteSideEffect(p.ID, p.BuildID, cap, req)

	case "timeout_once":
		if attempt == 1 {
			select {
			case <-time.After(g.OpDelay):
			case <-ctx.Done():
				return nil, ctx.Err()
			}
		}
		return g.Store.ExecuteSideEffect(p.ID, p.BuildID, cap, req)

	case "error":
		return nil, fmt.Errorf("plugin %s (%s) returned failure for %s: simulated downstream fault", p.ID, p.BuildID, cap)

	case "", "ok":
		return g.Store.ExecuteSideEffect(p.ID, p.BuildID, cap, req)

	default:
		return nil, fmt.Errorf("unknown fault scenario %q", req.Fault)
	}
}
