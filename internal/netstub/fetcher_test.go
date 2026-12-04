package netstub

import (
	"errors"
	"testing"
)

func TestExternalRequestsRefused(t *testing.T) {
	f := NewOffline()
	_, err := f.Head("https://example.com/x.png")
	if !errors.Is(err, ErrOffline) {
		t.Fatalf("expected ErrOffline, got %v", err)
	}
}

func TestLoopbackServedFromLocalTable(t *testing.T) {
	f := NewOffline()
	f.RegisterLocal("http://127.0.0.1:8080/a.png", Meta{
		URL: "http://127.0.0.1:8080/a.png", Status: 200, ContentType: "image/png",
	})
	m, err := f.Head("http://127.0.0.1:8080/a.png")
	if err != nil {
		t.Fatal(err)
	}
	if m.Status != 200 || m.ContentType != "image/png" || !m.FromCache {
		t.Fatalf("meta = %+v", m)
	}
	if _, err := f.Head("http://127.0.0.1:8080/unknown"); !errors.Is(err, ErrOffline) {
		t.Fatalf("unknown local url should fail offline, got %v", err)
	}
}
