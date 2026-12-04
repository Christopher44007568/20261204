package mediator

import "testing"

func TestCloseSandboxInvalidatesPendingAndReleasesResources(t *testing.T) {
	broker, _ := testBroker()
	sandbox, token := openWithToken(t, broker, CapabilityFilePick, CapabilityDownload)

	pending, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "waiting")
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	grantedReq, err := broker.SubmitRequest(token.ID, CapabilityDownload, "save")
	if err != nil {
		t.Fatalf("submit grant: %v", err)
	}
	if _, err := broker.Grant(grantedReq.ID); err != nil {
		t.Fatalf("grant: %v", err)
	}

	res, err := broker.AddResource(sandbox.ID, "blob", "tmp.bin")
	if err != nil {
		t.Fatalf("add resource: %v", err)
	}

	if err := broker.CloseSandbox(sandbox.ID); err != nil {
		t.Fatalf("close: %v", err)
	}

	invalidated, _ := broker.FindRequest(pending.ID)
	if invalidated.Status != StatusInvalidated {
		t.Fatalf("pending request should be invalidated, got %s", invalidated.Status)
	}
	if !res.Released {
		t.Fatal("temporary resource should be released on sandbox close")
	}
	if !token.Revoked {
		t.Fatal("token should be revoked when sandbox closes")
	}
	if _, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "after close"); err != ErrSandboxClosed {
		t.Fatalf("expected ErrSandboxClosed, got %v", err)
	}

	history := broker.History()
	hasInvalidated := false
	for _, entry := range history {
		if entry.ID == pending.ID && entry.Status == StatusInvalidated {
			hasInvalidated = true
		}
	}
	if !hasInvalidated {
		t.Fatalf("invalidated request must enter history: %+v", history)
	}
}

func TestRequestRequiresCapabilityInToken(t *testing.T) {
	broker, _ := testBroker()
	sandbox, token := openWithToken(t, broker, CapabilityToast)

	if _, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "not allowed"); err != ErrCapabilityMissing {
		t.Fatalf("expected ErrCapabilityMissing, got %v", err)
	}
	if _, err := broker.SubmitRequest("tok_missing", CapabilityToast, "x"); err != ErrTokenNotFound {
		t.Fatalf("expected ErrTokenNotFound, got %v", err)
	}
	if sandbox.State != SandboxOpen {
		t.Fatal("sandbox stays open after a scope rejection")
	}
}

func TestGrantCreatesResourceForFileCapabilities(t *testing.T) {
	broker, _ := testBroker()
	sandbox, token := openWithToken(t, broker, CapabilityFilePick, CapabilityToast)

	fileReq, _ := broker.SubmitRequest(token.ID, CapabilityFilePick, "pick")
	granted, err := broker.Grant(fileReq.ID)
	if err != nil {
		t.Fatalf("grant: %v", err)
	}
	if granted.ResourceID == "" {
		t.Fatal("file:pick grant should allocate a temporary resource")
	}

	toastReq, _ := broker.SubmitRequest(token.ID, CapabilityToast, "ping")
	toastGrant, err := broker.Grant(toastReq.ID)
	if err != nil {
		t.Fatalf("grant toast: %v", err)
	}
	if toastGrant.ResourceID != "" {
		t.Fatal("toast grant should not allocate a resource")
	}

	got, err := broker.GetSandbox(sandbox.ID)
	if err != nil {
		t.Fatalf("get sandbox: %v", err)
	}
	if len(got.Resources) != 1 {
		t.Fatalf("expected one sandbox resource, got %d", len(got.Resources))
	}
}
