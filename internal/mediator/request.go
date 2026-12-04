package mediator

// SubmitRequest is called by the host after a component asks for a capability
// over postMessage. It validates the token before creating a pending request;
// an expired/revoked/closed token is rejected and recorded as history.
func (b *Broker) SubmitRequest(tokenID string, capability Capability, reason string) (*PermissionRequest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	token, err := b.validateToken(tokenID)
	if err != nil {
		return nil, err
	}
	if !token.allows(capability) {
		return nil, ErrCapabilityMissing
	}

	req := &PermissionRequest{
		ID:         b.nextID("req"),
		TokenID:    token.ID,
		SandboxID:  token.SandboxID,
		InstanceID: token.InstanceID,
		Capability: capability,
		Status:     StatusPending,
		Reason:     reason,
		CreatedAt:  b.now(),
	}
	b.requests[req.ID] = req
	return req, nil
}

// Grant approves a pending request. Grants are per capability and accumulate,
// so denying a different request never revokes an earlier grant.
func (b *Broker) Grant(requestID string) (*PermissionRequest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	req, err := b.pending(requestID)
	if err != nil {
		return nil, err
	}

	if req.Capability == CapabilityFilePick || req.Capability == CapabilityDownload {
		res, err := b.addResourceLocked(req.SandboxID, string(req.Capability), "grant:"+string(req.Capability))
		if err != nil {
			return nil, err
		}
		req.ResourceID = res.ID
	}
	req.Status = StatusGranted
	req.ResolvedAt = b.now()
	b.history = append(b.history, req)
	return req, nil
}

// Deny rejects a single pending request. Only that request is affected; other
// granted capabilities of the same instance remain valid.
func (b *Broker) Deny(requestID, reason string) (*PermissionRequest, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	req, err := b.pending(requestID)
	if err != nil {
		return nil, err
	}
	req.Status = StatusDenied
	req.Reason = reason
	req.ResolvedAt = b.now()
	b.history = append(b.history, req)
	return req, nil
}

// MarkTokenExpired marks a token as expired so every later request carrying it
// is rejected, and flushes its still-pending requests into history as expired.
// It is idempotent and works even when no request is currently pending.
func (b *Broker) MarkTokenExpired(tokenID string) int {
	b.mu.Lock()
	defer b.mu.Unlock()

	token, ok := b.tokens[tokenID]
	if !ok {
		return 0
	}
	now := b.now()
	count := 0
	for _, req := range b.requests {
		if req.TokenID == tokenID && req.Status == StatusPending {
			req.Status = StatusExpired
			req.ResolvedAt = now
			b.history = append(b.history, req)
			count++
		}
	}
	token.ExpiredMarked = true
	return count
}

// ActiveGrants lists capabilities currently granted for an instance and still
// backed by a live (non-expired, non-revoked, open-sandbox) token.
func (b *Broker) ActiveGrants(instanceID string) []Capability {
	b.mu.RLock()
	defer b.mu.RUnlock()

	now := b.now()
	granted := map[Capability]bool{}
	for _, req := range b.requests {
		if req.InstanceID != instanceID || req.Status != StatusGranted {
			continue
		}
		token := b.tokens[req.TokenID]
		if token == nil || token.Revoked || token.Expired(now) {
			continue
		}
		if sandbox := b.sandboxes[token.SandboxID]; sandbox == nil || sandbox.State != SandboxOpen {
			continue
		}
		granted[req.Capability] = true
	}
	out := make([]Capability, 0, len(granted))
	for _, capability := range AllCapabilities {
		if granted[capability] {
			out = append(out, capability)
		}
	}
	return out
}

func (b *Broker) pending(requestID string) (*PermissionRequest, error) {
	req, ok := b.requests[requestID]
	if !ok {
		return nil, ErrRequestNotFound
	}
	if req.Status != StatusPending {
		return nil, ErrRequestNotPending
	}
	if _, err := b.validateToken(req.TokenID); err != nil {
		return nil, err
	}
	return req, nil
}

func (b *Broker) addResourceLocked(sandboxID, kind, name string) (*TempResource, error) {
	sandbox, ok := b.sandboxes[sandboxID]
	if !ok || sandbox.State != SandboxOpen {
		return nil, ErrSandboxClosed
	}
	res := &TempResource{
		ID:        b.nextID("res"),
		SandboxID: sandboxID,
		Kind:      kind,
		Name:      name,
		CreatedAt: b.now(),
	}
	b.resources[res.ID] = res
	sandbox.Resources = append(sandbox.Resources, res)
	return res, nil
}
