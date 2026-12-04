package mediator

import (
	"testing"
	"time"
)

func testBroker() (*Broker, *time.Time) {
	now := time.Date(2026, 12, 4, 10, 0, 0, 0, time.UTC)
	broker := NewWithClock(func() time.Time { return now }, time.Minute)
	return broker, &now
}

func openWithToken(t *testing.T, broker *Broker, caps ...Capability) (*Sandbox, *Token) {
	t.Helper()
	sandbox := broker.OpenSandbox()
	token, err := broker.IssueToken(sandbox.ID, caps)
	if err != nil {
		t.Fatalf("issue token: %v", err)
	}
	return sandbox, token
}

func TestTokenExpiryRejectsAndRecordsHistory(t *testing.T) {
	broker, now := testBroker()
	sandbox, token := openWithToken(t, broker, CapabilityFilePick)

	req, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "import")
	if err != nil {
		t.Fatalf("submit before expiry: %v", err)
	}
	if got := broker.MarkTokenExpired(token.ID); got != 1 {
		t.Fatalf("expected 1 expired request, got %d", got)
	}

	*now = now.Add(2 * time.Minute)
	if _, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "again"); err != ErrTokenExpired {
		t.Fatalf("expected ErrTokenExpired, got %v", err)
	}

	expired, _ := broker.FindRequest(req.ID)
	if expired.Status != StatusExpired {
		t.Fatalf("expected expired status, got %s", expired.Status)
	}
	history := broker.History()
	if len(history) != 1 || history[0].Status != StatusExpired {
		t.Fatalf("expected one expired history entry, got %+v", history)
	}
	if sandbox.State != SandboxOpen {
		t.Fatal("sandbox should remain open after token expiry")
	}
}

func TestRebuildDoesNotInheritOldToken(t *testing.T) {
	broker, now := testBroker()
	old, oldToken := openWithToken(t, broker, CapabilityToast)

	fresh, err := broker.RebuildInstance(old.ID)
	if err != nil {
		t.Fatalf("rebuild: %v", err)
	}
	if fresh.ID == old.ID || fresh.InstanceID == old.InstanceID {
		t.Fatal("rebuilt sandbox must have new sandbox and instance identity")
	}

	if _, err := broker.SubmitRequest(oldToken.ID, CapabilityToast, "x"); err == nil {
		t.Fatal("old token must be rejected after rebuild")
	}
	if !oldToken.Revoked {
		t.Fatal("old token should be revoked on rebuild")
	}
	if old.State != SandboxClosed || fresh.State != SandboxOpen {
		t.Fatal("rebuild must close old sandbox and open new one")
	}

	newToken, err := broker.IssueToken(fresh.ID, []Capability{CapabilityToast})
	if err != nil {
		t.Fatalf("issue new token: %v", err)
	}
	if newToken.ID == oldToken.ID || newToken.InstanceID != fresh.InstanceID {
		t.Fatal("new token must bind to the rebuilt instance")
	}
	if _, err := broker.SubmitRequest(newToken.ID, CapabilityToast, "fresh"); err != nil {
		t.Fatalf("new token request failed: %v", err)
	}
	_ = now
}

func TestDenyDoesNotAffectOtherGrants(t *testing.T) {
	broker, _ := testBroker()
	_, token := openWithToken(t, broker, CapabilityFilePick, CapabilityDownload, CapabilityToast)

	fileReq, err := broker.SubmitRequest(token.ID, CapabilityFilePick, "pick")
	if err != nil {
		t.Fatalf("file request: %v", err)
	}
	downloadReq, err := broker.SubmitRequest(token.ID, CapabilityDownload, "save")
	if err != nil {
		t.Fatalf("download request: %v", err)
	}
	toastReq, err := broker.SubmitRequest(token.ID, CapabilityToast, "notify")
	if err != nil {
		t.Fatalf("toast request: %v", err)
	}

	if _, err := broker.Grant(fileReq.ID); err != nil {
		t.Fatalf("grant file: %v", err)
	}
	if _, err := broker.Deny(downloadReq.ID, "user declined"); err != nil {
		t.Fatalf("deny download: %v", err)
	}
	if _, err := broker.Grant(toastReq.ID); err != nil {
		t.Fatalf("grant toast: %v", err)
	}

	grants := broker.ActiveGrants(token.InstanceID)
	if len(grants) != 2 {
		t.Fatalf("expected two surviving grants, got %v", grants)
	}
	denied, _ := broker.FindRequest(downloadReq.ID)
	if denied.Status != StatusDenied {
		t.Fatal("download request should be denied")
	}
}
