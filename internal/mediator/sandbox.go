package mediator

// OpenSandbox creates a sandbox for a fresh plugin instance. Each open (a
// rebuild or page refresh) gets a new instance identity and no inherited token.
func (b *Broker) OpenSandbox() *Sandbox {
	b.mu.Lock()
	defer b.mu.Unlock()

	sandbox := &Sandbox{
		ID:         b.nextID("sbx"),
		InstanceID: b.nextID("inst"),
		State:      SandboxOpen,
		Resources:  []*TempResource{},
	}
	b.sandboxes[sandbox.ID] = sandbox
	return sandbox
}

// GetSandbox returns a sandbox by ID.
func (b *Broker) GetSandbox(id string) (*Sandbox, error) {
	b.mu.RLock()
	defer b.mu.RUnlock()
	sandbox, ok := b.sandboxes[id]
	if !ok {
		return nil, ErrSandboxNotFound
	}
	return sandbox, nil
}

// CloseSandbox closes the sandbox: every pending request is invalidated, all
// temporary resources are released, and tokens are revoked so they cannot be
// reused after the sandbox is gone.
func (b *Broker) CloseSandbox(id string) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	sandbox, ok := b.sandboxes[id]
	if !ok {
		return ErrSandboxNotFound
	}

	now := b.now()
	sandbox.State = SandboxClosed

	for _, token := range b.tokens {
		if token.SandboxID == id {
			token.Revoked = true
		}
	}
	for _, req := range b.requests {
		if req.SandboxID == id && req.Status == StatusPending {
			req.Status = StatusInvalidated
			req.ResolvedAt = now
			b.history = append(b.history, req)
		}
	}
	for _, res := range b.resources {
		if res.SandboxID == id {
			res.Released = true
		}
	}
	return nil
}

// AddResource registers a temporary resource owned by a sandbox.
func (b *Broker) AddResource(sandboxID, kind, name string) (*TempResource, error) {
	b.mu.Lock()
	defer b.mu.Unlock()

	sandbox, ok := b.sandboxes[sandboxID]
	if !ok {
		return nil, ErrSandboxNotFound
	}
	if sandbox.State != SandboxOpen {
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

// validateToken resolves a token and enforces sandbox, revocation and TTL rules.
func (b *Broker) validateToken(tokenID string) (*Token, error) {
	token, ok := b.tokens[tokenID]
	if !ok {
		return nil, ErrTokenNotFound
	}
	sandbox, ok := b.sandboxes[token.SandboxID]
	if !ok || sandbox.State != SandboxOpen {
		return nil, ErrSandboxClosed
	}
	if token.Revoked {
		return nil, ErrTokenRevoked
	}
	if token.Expired(b.now()) {
		return nil, ErrTokenExpired
	}
	return token, nil
}
