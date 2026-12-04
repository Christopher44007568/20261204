package mediator

// IssueToken mints a short-lived capability token for one plugin instance.
// A new token is issued on each rebuild/refresh; callers revoke prior tokens
// separately (e.g. via RebuildInstance) so an old token never carries over.
func (b *Broker) IssueToken(sandboxID string, caps []Capability) (*Token, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	sandbox, ok := b.sandboxes[sandboxID]
	if !ok {
		return nil, ErrSandboxNotFound
	}
	if sandbox.State != SandboxOpen {
		return nil, ErrSandboxClosed
	}

	now := b.now()
	token := &Token{
		ID:           b.nextID("tok"),
		SandboxID:    sandboxID,
		InstanceID:   sandbox.InstanceID,
		Capabilities: normalizeCaps(caps),
		IssuedAt:     now,
		ExpiresAt:    now.Add(b.ttl),
	}
	b.tokens[token.ID] = token
	return token, nil
}

// RebuildInstance represents a component rebuild or page refresh. The existing
// sandbox is closed (invalidating its pending work and resources) and a fresh
// sandbox with a new instance identity is opened; no token is inherited.
func (b *Broker) RebuildInstance(oldSandboxID string) (*Sandbox, error) {
	if err := b.CloseSandbox(oldSandboxID); err != nil {
		return nil, err
	}
	return b.OpenSandbox(), nil
}

// GetToken returns a token by ID without enforcing expiry.
func (b *Broker) GetToken(id string) (*Token, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	token, ok := b.tokens[id]
	if !ok {
		return nil, ErrTokenNotFound
	}
	return token, nil
}

func normalizeCaps(in []Capability) []Capability {
	seen := map[Capability]bool{}
	out := make([]Capability, 0, len(in))
	for _, capability := range in {
		if !validCapability(capability) || seen[capability] {
			continue
		}
		seen[capability] = true
		out = append(out, capability)
	}
	return out
}

func validCapability(want Capability) bool {
	for _, capability := range AllCapabilities {
		if capability == want {
			return true
		}
	}
	return false
}

func (t *Token) allows(want Capability) bool {
	for _, capability := range t.Capabilities {
		if capability == want {
			return true
		}
	}
	return false
}
