package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestServer() *Server {
	return NewServer(NewImportStore())
}

func doParse(t *testing.T, srv *Server, css string) parseResponse {
	t.Helper()
	body, _ := json.Marshal(parseRequest{CSS: css})
	req := httptest.NewRequest(http.MethodPost, "/api/theme-import/parse", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("parse failed: %d %s", rec.Code, rec.Body.String())
	}
	var resp parseResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp
}

func TestParseCommitFlow(t *testing.T) {
	srv := newTestServer()
	parsed := doParse(t, srv, "--color-primary: #123456; --evil: url(http://x)")
	if parsed.RequestID == "" || len(parsed.Variables) != 1 || len(parsed.Rejected) != 1 {
		t.Fatalf("unexpected parse response: %+v", parsed)
	}
	body, _ := json.Marshal(commitRequest{RequestID: parsed.RequestID})
	req := httptest.NewRequest(http.MethodPost, "/api/theme-import/commit", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("commit failed: %d %s", rec.Code, rec.Body.String())
	}
	var committed commitResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &committed); err != nil {
		t.Fatal(err)
	}
	if committed.ThemeVersion != 1 || len(committed.Applied) != 1 {
		t.Fatalf("unexpected commit response: %+v", committed)
	}
}

func TestCancelIsIndependent(t *testing.T) {
	srv := newTestServer()
	first := doParse(t, srv, "--color-a: red")
	second := doParse(t, srv, "--color-b: blue")

	// Cancel only the first request.
	body, _ := json.Marshal(cancelRequest{RequestID: first.RequestID})
	req := httptest.NewRequest(http.MethodPost, "/api/theme-import/cancel", bytes.NewReader(body))
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("cancel failed: %d", rec.Code)
	}

	// First request can no longer commit.
	body, _ = json.Marshal(commitRequest{RequestID: first.RequestID})
	req = httptest.NewRequest(http.MethodPost, "/api/theme-import/commit", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("expected 409 for cancelled request, got %d", rec.Code)
	}

	// Second request is unaffected and still commits.
	body, _ = json.Marshal(commitRequest{RequestID: second.RequestID})
	req = httptest.NewRequest(http.MethodPost, "/api/theme-import/commit", bytes.NewReader(body))
	rec = httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("second commit should succeed, got %d", rec.Code)
	}
}

func TestStatusEndpoint(t *testing.T) {
	srv := newTestServer()
	parsed := doParse(t, srv, "--color-a: red")
	req := httptest.NewRequest(http.MethodGet, "/api/theme-import/status?requestId="+parsed.RequestID, nil)
	rec := httptest.NewRecorder()
	srv.routes().ServeHTTP(rec, req)
	var resp statusResponse
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Status != "pending" {
		t.Fatalf("expected pending, got %s", resp.Status)
	}
}
