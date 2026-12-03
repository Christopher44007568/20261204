package client

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"a11yremediation/internal/httpapi"
	"a11yremediation/internal/remediation"
)

func newClientServer(t *testing.T) (*Client, *httptest.Server, *httpapi.FaultPolicy) {
	t.Helper()
	svc := remediation.NewService()
	faults := httpapi.NewFaultPolicy()
	server := httptest.NewServer(httpapi.NewServer(svc, faults).Handler())
	t.Cleanup(server.Close)
	var sleeps []time.Duration
	var mu sync.Mutex
	cli := New(Config{
		BaseURL:     server.URL,
		MaxRetries:  4,
		BaseBackoff: time.Millisecond,
		Sleep: func(d time.Duration) {
			mu.Lock()
			sleeps = append(sleeps, d)
			mu.Unlock()
		},
	})
	t.Cleanup(func() {
		mu.Lock()
		defer mu.Unlock()
		if len(sleeps) == 0 {
			t.Errorf("expected retry backoff sleeps, got none")
		}
	})
	return cli, server, faults
}

func TestClientRetriesTransient503AndSucceeds(t *testing.T) {
	cli, _, faults := newClientServer(t)
	faults.InjectFailures("POST", "/api/v1/plans", 2)

	status, payload, err := cli.Do(context.Background(), "POST", "/api/v1/plans",
		map[string]string{"name": "retry-plan"})
	if err != nil {
		t.Fatalf("retry should succeed: %v", err)
	}
	if status != http.StatusCreated {
		t.Fatalf("expected 201 after retries, got %d payload %s", status, payload)
	}

	status, _, err = cli.Do(context.Background(), "GET", "/api/v1/health", nil)
	if err != nil || status != http.StatusOK {
		t.Fatalf("expected direct success, got status=%d err=%v", status, err)
	}
}

func TestClientExhaustedRetriesReturnsExplicitError(t *testing.T) {
	svc := remediation.NewService()
	faults := httpapi.NewFaultPolicy()
	server := httptest.NewServer(httpapi.NewServer(svc, faults).Handler())
	defer server.Close()
	faults.InjectFailures("GET", "/api/v1/health", 10)

	cli := New(Config{BaseURL: server.URL, MaxRetries: 3, BaseBackoff: time.Millisecond})
	_, _, err := cli.Do(context.Background(), "GET", "/api/v1/health", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) {
		t.Fatalf("expected APIError, got %T %v", err, err)
	}
	if apiErr.Status != http.StatusServiceUnavailable || !apiErr.Retryable ||
		apiErr.Attempts != 3 || apiErr.Code != "TEMPORARILY_UNAVAILABLE" {
		t.Fatalf("unexpected explicit error state: %+v", apiErr)
	}
}

type countingTransport struct {
	inner http.RoundTripper
	calls *int32
}

func (c *countingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	atomic.AddInt32(c.calls, 1)
	return c.inner.RoundTrip(req)
}

func TestClientNonRetryable4xxNoRetry(t *testing.T) {
	svc := remediation.NewService()
	server := httptest.NewServer(httpapi.NewServer(svc, httpapi.NewFaultPolicy()).Handler())
	defer server.Close()

	var calls int32
	counting := &countingTransport{inner: server.Client().Transport, calls: &calls}
	cli := New(Config{
		BaseURL:     server.URL,
		HTTPClient:  &http.Client{Transport: counting},
		MaxRetries:  3,
		BaseBackoff: time.Millisecond,
	})

	_, _, err := cli.Do(context.Background(), "GET", "/api/v1/plans/missing", nil)
	var apiErr *APIError
	if !errors.As(err, &apiErr) || apiErr.Status != http.StatusNotFound || apiErr.Retryable {
		t.Fatalf("expected non-retryable 404, got %+v", err)
	}
	if got := atomic.LoadInt32(&calls); got != 1 {
		t.Fatalf("404 must not be retried, transport calls=%d", got)
	}
}
