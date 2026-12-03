package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func newTestServer(t *testing.T, timeout time.Duration) (*httptest.Server, *Store, *Queue) {
	t.Helper()
	store := NewStore()
	san := NewSanitizer(timeout, 5*time.Second, store.flakyShouldFail)
	q := NewQueue(store, san)
	q.Start(3)
	srv := httptest.NewServer(NewServer(store, q))
	t.Cleanup(func() {
		srv.Close()
		q.Stop()
	})
	return srv, store, q
}

func post(t *testing.T, srv *httptest.Server, path, body, session string) (int, map[string]any) {
	t.Helper()
	req, _ := http.NewRequest("POST", srv.URL+path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	if session != "" {
		req.Header.Set("X-Session", session)
	}
	resp, err := srv.Client().Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func submit(t *testing.T, srv *httptest.Server, owner, ctype, content string) string {
	t.Helper()
	code, body := post(t, srv, "/tasks",
		fmt.Sprintf(`{"owner":%q,"type":%q,"content":%q}`, owner, ctype, content), "")
	if code != http.StatusCreated {
		t.Fatalf("submit failed: %d %v", code, body)
	}
	return body["id"].(string)
}

func waitTask(t *testing.T, srv *httptest.Server, id string) map[string]any {
	t.Helper()
	for i := 0; i < 200; i++ {
		resp, err := srv.Client().Get(srv.URL + "/tasks/" + id)
		if err != nil {
			t.Fatal(err)
		}
		var body map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&body)
		resp.Body.Close()
		s := body["sanitize"].(string)
		if s == string(SanitizeDone) || s == string(SanitizeFailed) {
			return body
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("task never settled: " + id)
	return nil
}

func TestSanitizeStripsScriptsAndHandlers(t *testing.T) {
	srv, _, _ := newTestServer(t, time.Second)
	id := submit(t, srv, "a", "html", `<p onclick="x()">hi</p><script>alert(1)</script>`)
	waitTask(t, srv, id)
	code, body := post(t, srv, "/tasks/"+id+"/preview", "", "s1")
	if code != http.StatusOK {
		t.Fatalf("preview: %d", code)
	}
	p := body["preview"].(string)
	if strings.Contains(p, "script") || strings.Contains(p, "onclick") {
		t.Fatalf("unsafe preview: %s", p)
	}
}

func TestFailureDoesNotBlockOthersAndRetryCreatesNewTask(t *testing.T) {
	srv, _, _ := newTestServer(t, 200*time.Millisecond)
	slow := submit(t, srv, "a", "markdown", "data-flaky slow")
	ok1 := submit(t, srv, "b", "html", "<p>fine</p>")
	ok2 := submit(t, srv, "c", "svg", "<svg><rect/></svg>")

	if got := waitTask(t, srv, slow)["sanitize"]; got != string(SanitizeFailed) {
		t.Fatalf("flaky task should fail, got %v", got)
	}
	for _, id := range []string{ok1, ok2} {
		if got := waitTask(t, srv, id)["sanitize"]; got != string(SanitizeDone) {
			t.Fatalf("task %s blocked by failure: %v", id, got)
		}
	}
	code, body := post(t, srv, "/tasks/"+slow+"/retry", "", "")
	if code != http.StatusCreated {
		t.Fatalf("retry: %d", code)
	}
	newID := body["id"].(string)
	if newID == slow || body["replaces"] != slow {
		t.Fatalf("retry must create a new task replacing the old one: %v", body)
	}
	if got := waitTask(t, srv, newID)["sanitize"]; got != string(SanitizeDone) {
		t.Fatalf("retried task should succeed locally, got %v", got)
	}
}

func TestRejectPurgesContentEverywhere(t *testing.T) {
	srv, store, _ := newTestServer(t, time.Second)
	id := submit(t, srv, "a", "svg", `<svg onload="x()"><rect/></svg>`)
	waitTask(t, srv, id)
	post(t, srv, "/tasks/"+id+"/preview", "", "s1")
	if store.SessionCacheSize("s1") != 1 {
		t.Fatal("preview should be cached")
	}
	if code, _ := post(t, srv, "/tasks/"+id+"/reject", `{"by":"rev"}`, ""); code != http.StatusOK {
		t.Fatalf("reject: %d", code)
	}
	for _, path := range []string{"/tasks/" + id + "/open", "/tasks/" + id + "/preview", "/tasks/" + id + "/retry"} {
		code, _ := post(t, srv, path, "", "s1")
		if code != http.StatusGone && code != http.StatusMethodNotAllowed {
			t.Fatalf("POST %s after reject: got %d, want 410", path, code)
		}
		resp, _ := srv.Client().Get(srv.URL + path)
		if resp.StatusCode == http.StatusOK {
			t.Fatalf("GET %s after reject must not serve content", path)
		}
		resp.Body.Close()
	}
	if store.SessionCacheSize("s1") != 0 {
		t.Fatal("rejected content must be purged from session cache")
	}
	snap, _ := store.Snapshot(id)
	if snap.Raw != "" || snap.Preview != "" {
		t.Fatal("rejected content bytes must be purged from history")
	}
}

func TestContinueClearsSessionCacheOnSuccessAndFailure(t *testing.T) {
	srv, store, _ := newTestServer(t, time.Second)
	good := submit(t, srv, "a", "html", "<p>ok</p>")
	waitTask(t, srv, good)
	post(t, srv, "/tasks/"+good+"/preview", "", "s1")
	if code, _ := post(t, srv, "/tasks/"+good+"/continue", "", "s1"); code != http.StatusOK {
		t.Fatalf("continue: %d", code)
	}
	if store.SessionCacheSize("s1") != 0 {
		t.Fatal("cache must be cleared after successful continue")
	}
	post(t, srv, "/tasks/"+good+"/preview", "", "s1")
	code, _ := post(t, srv, "/tasks/iso-9999/continue", "", "s1")
	if code != http.StatusNotFound {
		t.Fatalf("continue on missing task: %d", code)
	}
	if store.SessionCacheSize("s1") != 0 {
		t.Fatal("cache must be cleared even when continue fails")
	}
}

func TestCloseRetainsUnfinishedAndRejectsNew(t *testing.T) {
	srv, _, _ := newTestServer(t, time.Second)
	pending := submit(t, srv, "dave", "markdown", "# later")
	done := submit(t, srv, "erin", "html", "<p>x</p>")
	waitTask(t, srv, done)
	post(t, srv, "/tasks/"+done+"/approve", `{"by":"rev"}`, "")

	code, body := post(t, srv, "/queue/close", "", "")
	if code != http.StatusOK {
		t.Fatalf("close: %d", code)
	}
	retained := body["retained"].([]any)
	if len(retained) != 1 || retained[0].(map[string]any)["id"] != pending {
		t.Fatalf("unfinished task must be retained, got %v", retained)
	}
	if retained[0].(map[string]any)["owner"] != "dave" {
		t.Fatal("retained task must keep its owner")
	}
	if code, _ := post(t, srv, "/tasks", `{"owner":"x","type":"html","content":"<p/>"}`, ""); code != http.StatusConflict {
		t.Fatalf("submit after close: %d", code)
	}
}

func TestOpenRequiresApproval(t *testing.T) {
	srv, _, _ := newTestServer(t, time.Second)
	id := submit(t, srv, "a", "html", "<p>secret</p>")
	waitTask(t, srv, id)
	resp, _ := srv.Client().Get(srv.URL + "/tasks/" + id + "/open")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("open before approval: %d", resp.StatusCode)
	}
	resp.Body.Close()
	post(t, srv, "/tasks/"+id+"/approve", `{"by":"rev"}`, "")
	resp, _ = srv.Client().Get(srv.URL + "/tasks/" + id + "/open")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("open after approval: %d", resp.StatusCode)
	}
	resp.Body.Close()
}
