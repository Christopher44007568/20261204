package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func newTestServer() *httptest.Server {
	mux := http.NewServeMux()
	mux.Handle("/api/datasets/", apiHandler(newStore()))
	return httptest.NewServer(mux)
}

func get(t *testing.T, url, reqID string) (*http.Response, envelope) {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if reqID != "" {
		req.Header.Set("X-Request-Id", reqID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var env envelope
	if err := json.NewDecoder(resp.Body).Decode(&env); err != nil {
		t.Fatal(err)
	}
	return resp, env
}

func TestVersionKeyedStructuredResponse(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	_, env := get(t, srv.URL+"/api/datasets/ds-001/versions/1", "req-v1")
	if !env.OK {
		t.Fatalf("expected ok, got %+v", env)
	}
	var v1 DatasetVersion
	raw, _ := json.Marshal(env.Data)
	if err := json.Unmarshal(raw, &v1); err != nil {
		t.Fatal(err)
	}
	if v1.Version != 1 || v1.Sensitivity != "public" || v1.PackageURI != "pkg://ds-001/v1" {
		t.Fatalf("v1 mismatch: %+v", v1)
	}

	_, env2 := get(t, srv.URL+"/api/datasets/ds-001/versions/2", "req-v2")
	raw2, _ := json.Marshal(env2.Data)
	var v2 DatasetVersion
	if err := json.Unmarshal(raw2, &v2); err != nil {
		t.Fatal(err)
	}
	if v2.Version != 2 || v2.Sensitivity != "internal" || len(v2.Citations) != 2 {
		t.Fatalf("v2 mismatch: %+v", v2)
	}
}

func TestRequestIdentityPreserved(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	resp, env := get(t, srv.URL+"/api/datasets/ds-001/versions/1", "client-abc-123")
	if env.RequestID != "client-abc-123" {
		t.Fatalf("body requestId not preserved: %q", env.RequestID)
	}
	if got := resp.Header.Get("X-Request-Id"); got != "client-abc-123" {
		t.Fatalf("header X-Request-Id not preserved: %q", got)
	}

	// 错误响应同样保留请求身份。
	_, env404 := get(t, srv.URL+"/api/datasets/ds-001/versions/99", "client-err-1")
	if env404.RequestID != "client-err-1" || env404.OK {
		t.Fatalf("error envelope mismatch: %+v", env404)
	}

	// 未提供身份时由服务端生成。
	_, envGen := get(t, srv.URL+"/api/datasets/ds-001/versions/1", "")
	if envGen.RequestID == "" {
		t.Fatal("expected generated requestId")
	}
}

func TestVersionList(t *testing.T) {
	srv := newTestServer()
	defer srv.Close()

	_, env := get(t, srv.URL+"/api/datasets/ds-001/versions", "req-list")
	if !env.OK {
		t.Fatalf("expected ok, got %+v", env)
	}
	var versions []DatasetVersion
	raw, _ := json.Marshal(env.Data)
	if err := json.Unmarshal(raw, &versions); err != nil {
		t.Fatal(err)
	}
	if len(versions) != 2 {
		t.Fatalf("expected 2 versions, got %d", len(versions))
	}
}
