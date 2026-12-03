package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"time"
)

// RunDemo drives the isolation queue with sample HTML, SVG and Markdown
// content against a local in-process server. It demonstrates: per-task
// sanitize state, a flaky Markdown sample that times out and then succeeds
// on local retry, rejection purging, session-cache cleanup on continue,
// and queue close retaining unfinished tasks.
func RunDemo(store *Store, queue *Queue) {
	srv := httptest.NewServer(NewServer(store, queue))
	defer srv.Close()
	c := srv.Client()
	step := func(format string, args ...any) {
		fmt.Printf("\n== "+format+" ==\n", args...)
	}
	post := func(path, body, session string) (int, []byte) {
		req, _ := http.NewRequest("POST", srv.URL+path, bytes.NewBufferString(body))
		req.Header.Set("Content-Type", "application/json")
		if session != "" {
			req.Header.Set("X-Session", session)
		}
		resp, err := c.Do(req)
		if err != nil {
			fmt.Println("request error:", err)
			return 0, nil
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	get := func(path string) (int, []byte) {
		resp, err := c.Get(srv.URL + path)
		if err != nil {
			fmt.Println("request error:", err)
			return 0, nil
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, b
	}
	taskID := func(body []byte) string {
		var t Task
		_ = json.Unmarshal(body, &t)
		return t.ID
	}
	waitState := func(id string) Task {
		for i := 0; i < 100; i++ {
			_, b := get("/tasks/" + id)
			var t Task
			_ = json.Unmarshal(b, &t)
			if t.Sanitize == SanitizeDone || t.Sanitize == SanitizeFailed {
				return t
			}
			time.Sleep(50 * time.Millisecond)
		}
		return Task{}
	}

	step("1. submit HTML / SVG / flaky Markdown samples")
	_, b1 := post("/tasks", `{"owner":"alice","type":"html","content":"<p>hi</p><script>alert(1)</script>"}`, "")
	_, b2 := post("/tasks", `{"owner":"bob","type":"svg","content":"<svg onload=alert(1)><rect/></svg>"}`, "")
	_, b3 := post("/tasks", `{"owner":"carol","type":"markdown","content":"# Report\ndata-flaky slow fetch"}`, "")
	htmlID, svgID, mdID := taskID(b1), taskID(b2), taskID(b3)
	fmt.Println("tasks:", htmlID, svgID, mdID)

	step("2. wait for sanitize; flaky markdown times out, others succeed")
	th, ts, tm := waitState(htmlID), waitState(svgID), waitState(mdID)
	fmt.Printf("html=%s svg=%s markdown=%s (%s)\n", th.Sanitize, ts.Sanitize, tm.Sanitize, tm.SanitizeErr)
	fmt.Println("-> one failed task did not block the others")

	step("3. retry the timed-out markdown: a NEW task is created and succeeds")
	code, b4 := post("/tasks/"+mdID+"/retry", "", "")
	md2 := taskID(b4)
	tm2 := waitState(md2)
	fmt.Printf("retry -> %d, new task %s sanitize=%s\n", code, md2, tm2.Sanitize)

	step("4. preview caches per session; continue clears the cache (success or failure)")
	code, _ = post("/tasks/"+htmlID+"/preview", "", "sess-1")
	fmt.Printf("preview=%d, session cache size=%d\n", code, store.SessionCacheSize("sess-1"))
	code, _ = post("/tasks/"+htmlID+"/continue", "", "sess-1")
	fmt.Printf("continue=%d, session cache size after=%d\n", code, store.SessionCacheSize("sess-1"))

	step("5. reject the SVG: purged from history and cache, cannot reopen")
	post("/tasks/"+svgID+"/reject", `{"by":"reviewer-1"}`, "")
	code, _ = get("/tasks/" + svgID + "/open")
	fmt.Printf("open rejected -> %d (410 Gone)\n", code)
	code, _ = post("/tasks/"+svgID+"/preview", "", "sess-2")
	fmt.Printf("preview rejected -> %d (410 Gone)\n", code)

	step("6. approve the HTML and open it")
	post("/tasks/"+htmlID+"/approve", `{"by":"reviewer-1"}`, "")
	code, body := get("/tasks/" + htmlID + "/open")
	fmt.Printf("open approved -> %d, body=%s\n", code, string(body))

	step("7. close the queue: unfinished tasks stay owned, new submits rejected")
	post("/tasks", `{"owner":"dave","type":"markdown","content":"# pending review"}`, "")
	code, b5 := post("/queue/close", "", "")
	fmt.Printf("close -> %d %s\n", code, string(b5))
	code, b6 := post("/tasks", `{"owner":"eve","type":"html","content":"<p>late</p>"}`, "")
	fmt.Printf("submit after close -> %d %s\n", code, string(b6))
}
