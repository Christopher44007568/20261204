package pub

import (
	"bytes"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

type testEnv struct {
	store *Store
	srv   *Server
	http  *httptest.Server
}

func newTestEnv(t *testing.T) *testEnv {
	t.Helper()
	dir := t.TempDir()
	store, err := NewStore(dir, DefaultCatalog())
	if err != nil {
		t.Fatalf("NewStore: %v", err)
	}
	srv := NewServer(store, nil)
	hs := httptest.NewServer(srv.Handler())
	t.Cleanup(hs.Close)
	return &testEnv{store: store, srv: srv, http: hs}
}

func (e *testEnv) do(t *testing.T, method, path string, body any, reqID string) (int, http.Header, map[string]any) {
	t.Helper()
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, e.http.URL+path, reader)
	if err != nil {
		t.Fatal(err)
	}
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if reqID != "" {
		req.Header.Set("X-Request-Id", reqID)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("request %s %s: %v", method, path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	var parsed map[string]any
	_ = json.Unmarshal(raw, &parsed)
	return resp.StatusCode, resp.Header, parsed
}

func (e *testEnv) uploadJSON(t *testing.T, caseID, slot, fileName, content, reqID string, baseRev int64) map[string]any {
	t.Helper()
	body := map[string]any{
		"slot_id":        slot,
		"file_name":      fileName,
		"mime":           "application/pdf",
		"content_base64": base64.StdEncoding.EncodeToString([]byte(content)),
		"request_id":     reqID,
	}
	if baseRev > 0 {
		body["base_rev"] = baseRev
	}
	status, headers, parsed := e.do(t, http.MethodPost, "/api/cases/"+caseID+"/attachments", body, reqID)
	if status != http.StatusOK {
		t.Fatalf("upload %s failed status=%d body=%s", slot, status, mustJSON(parsed))
	}
	if rid := headers.Get("X-Request-Id"); rid != reqID {
		t.Fatalf("X-Request-Id = %q, want %q", rid, reqID)
	}
	return parsed["case"].(map[string]any)
}

func mustJSON(v any) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func caseFromResp(t *testing.T, parsed map[string]any) map[string]any {
	t.Helper()
	if c, ok := parsed["case"].(map[string]any); ok {
		return c
	}
	return parsed
}

func TestHTTPHealthCatalogAndSeed(t *testing.T) {
	env := newTestEnv(t)
	status, _, health := env.do(t, "GET", "/api/health", nil, "")
	if status != 200 || health["ok"] != true {
		t.Fatalf("health = %d %v", status, health)
	}
	status, _, cat := env.do(t, "GET", "/api/catalog", nil, "")
	if status != 200 {
		t.Fatal(status)
	}
	types := cat["types"].([]any)
	if len(types) != 5 {
		t.Fatalf("catalog types = %d", len(types))
	}
	status, _, view := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "")
	if status != 200 {
		t.Fatal(status)
	}
	cl := view["checklist"].(map[string]any)
	if cl["submittable"] == true {
		t.Fatal("seed must not be submittable")
	}
	items := cl["items"].([]any)
	if len(items) != 11 { // 6 attachment rows + 5 declaration rows for research
		t.Fatalf("research checklist items = %d, want 11", len(items))
	}
	for _, it := range items {
		row := it.(map[string]any)
		if row["testid"] == "" {
			t.Fatal("every checklist item needs a stable testid")
		}
	}
}

func TestHTTPStaleRevisionDiscardedAndLogged(t *testing.T) {
	env := newTestEnv(t)
	// Current revision of seed case is 5.
	body := map[string]any{"article_type": "review", "base_rev": 999, "request_id": "stale-1"}
	status, headers, parsed := env.do(t, "POST", "/api/cases/"+SeedCaseID+"/type", body, "stale-1")
	if status != http.StatusConflict {
		t.Fatalf("stale write status = %d", status)
	}
	if headers.Get("X-Stale-Callback") != "discarded-logged" {
		t.Fatal("stale response must carry discard marker")
	}
	errBody := parsed["error"].(map[string]any)
	if errBody["code"] != "STALE_REVISION" {
		t.Fatalf("error code = %v", errBody["code"])
	}
	// The stale mutation did not apply.
	status, _, view := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "")
	if view["article_type"] != "research" {
		t.Fatal("stale type switch must not apply")
	}
	_ = status
	cur := parsed["case"].(map[string]any)
	staleLog := cur["stale_log"].([]any)
	if len(staleLog) != 1 {
		t.Fatalf("stale log = %d entries", len(staleLog))
	}
	if staleLog[0].(map[string]any)["kind"] != "stale_revision" {
		t.Fatal("stale entry must be traced")
	}
}

func TestHTTPConcurrentUploadsIsolatedPerRequest(t *testing.T) {
	env := newTestEnv(t)
	const n = 24
	var wg sync.WaitGroup
	errCh := make(chan error, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			rid := fmt.Sprintf("conc-req-%02d", i)
			body := map[string]any{
				"slot_id":        "manuscript",
				"file_name":      fmt.Sprintf("conc-%02d.pdf", i),
				"mime":           "application/pdf",
				"content_base64": base64.StdEncoding.EncodeToString([]byte(fmt.Sprintf("content-%d", i))),
				"request_id":     rid,
			}
			status, headers, parsed := env.do(t, http.MethodPost, "/api/cases/"+SeedCaseID+"/attachments", body, rid)
			if status != 200 {
				errCh <- fmt.Errorf("req %d status %d body %s", i, status, mustJSON(parsed))
				return
			}
			if headers.Get("X-Request-Id") != rid {
				errCh <- fmt.Errorf("req %d request id mismatch", i)
			}
		}(i)
	}
	wg.Wait()
	close(errCh)
	for err := range errCh {
		t.Error(err)
	}

	_, _, view := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "get-after-conc")
	att := view["attachments"].(map[string]any)["manuscript"].(map[string]any)
	versions := att["versions"].([]any)
	if len(versions) != 1+n {
		t.Fatalf("manuscript versions = %d, want %d", len(versions), 1+n)
	}
	if int(att["current_version"].(float64)) != 1+n {
		t.Fatal("current_version not advanced")
	}

	_, _, trace := env.do(t, "GET", "/api/debug/requests?limit=200", nil, "")
	recs := trace["requests"].([]any)
	byID := map[string]map[string]any{}
	for _, r := range recs {
		rec := r.(map[string]any)
		byID[rec["id"].(string)] = rec
	}
	for i := 0; i < n; i++ {
		rid := fmt.Sprintf("conc-req-%02d", i)
		rec, ok := byID[rid]
		if !ok {
			t.Fatalf("request trace missing %s", rid)
		}
		lines := rec["lines"].([]any)
		if len(lines) < 2 {
			t.Fatalf("%s isolated log lines = %v", rid, lines)
		}
		if rec["status"].(float64) != 200 {
			t.Fatalf("%s status = %v", rid, rec["status"])
		}
	}
	// Single-request capture returns exactly that request's isolated output.
	status, _, one := env.do(t, "GET", "/api/debug/requests/conc-req-07", nil, "")
	if status != 200 || one["id"] != "conc-req-07" {
		t.Fatalf("single trace = %d %v", status, one)
	}
}

func TestHTTPSourceDeletionShowsSavedResult(t *testing.T) {
	env := newTestEnv(t)
	status, _, del := env.do(t, "DELETE", "/api/sources/"+SeedSourceID, nil, "del-src")
	if status != 200 || del["ok"] != true {
		t.Fatalf("delete source = %d %v", status, del)
	}
	_, _, view := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "")
	if view["source_deleted"] != true {
		t.Fatal("case must flag source deleted")
	}
	src := view["source"].(map[string]any)
	if src["deleted"] != true || src["title"] != "面向城市交通的时空图神经网络预测研究" {
		t.Fatalf("saved source snapshot wrong: %v", src)
	}
	if view["title"] != "面向城市交通的时空图神经网络预测研究" {
		t.Fatal("case title (saved result) must remain")
	}
	att := view["attachments"].(map[string]any)
	if _, ok := att["manuscript"]; !ok {
		t.Fatal("saved attachments must remain after source deletion")
	}
	// Reload the store from disk (simulates close + re-enter).
	store2, err := NewStore(env.store.dataFile[:len(env.store.dataFile)-len("pubintake.json")], DefaultCatalog())
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := store2.GetCase(SeedCaseID)
	if err != nil {
		t.Fatal(err)
	}
	if !reloaded.SourceDeleted || len(reloaded.Attachments["manuscript"].Versions) != 1 {
		t.Fatal("reloaded saved result mismatch")
	}
}

func TestHTTPPendingCleanupTwoStepAndGate(t *testing.T) {
	env := newTestEnv(t)
	env.uploadJSON(t, SeedCaseID, "ethics_approval", "ethics.pdf", "ethics-bytes", "up-eth", 0)

	status, _, switched := env.do(t, "POST", "/api/cases/"+SeedCaseID+"/type",
		map[string]any{"article_type": "review", "request_id": "sw-1"}, "sw-1")
	if status != 200 {
		t.Fatalf("switch = %d %s", status, mustJSON(switched))
	}
	view := caseFromResp(t, switched)
	pending := view["pending"].([]any)
	if len(pending) != 1 {
		t.Fatalf("pending = %v", pending)
	}
	pid := pending[0].(map[string]any)["id"].(string)

	// Step 1: request confirmation (no deletion).
	status, _, req := env.do(t, "POST", fmt.Sprintf("/api/cases/%s/pending/%s/cleanup", SeedCaseID, pid),
		map[string]any{"confirm": false, "request_id": "clean-req"}, "clean-req")
	if status != 200 || req["awaiting_confirmation"] != true {
		t.Fatalf("cleanup request = %d %v", status, req)
	}
	reqCase := caseFromResp(t, req)
	if len(reqCase["pending"].([]any)) != 1 {
		t.Fatal("pending item must survive the confirmation request")
	}

	// Step 2: explicit confirm purges.
	status, _, conf := env.do(t, "POST", fmt.Sprintf("/api/cases/%s/pending/%s/cleanup", SeedCaseID, pid),
		map[string]any{"confirm": true, "request_id": "clean-ok"}, "clean-ok")
	if status != 200 {
		t.Fatalf("cleanup confirm = %d %s", status, mustJSON(conf))
	}
	confCase := caseFromResp(t, conf)
	if len(confCase["pending"].([]any)) != 0 {
		t.Fatal("pending item should be removed after confirmed cleanup")
	}

	// A fresh pending item cannot be cleaned with a direct confirm.
	env.do(t, "POST", "/api/cases/"+SeedCaseID+"/type", map[string]any{"article_type": "case_report"}, "sw-2")
	env.uploadJSON(t, SeedCaseID, "patient_consent", "consent.pdf", "consent-bytes", "up-consent", 0)
	env.do(t, "POST", "/api/cases/"+SeedCaseID+"/type", map[string]any{"article_type": "letter"}, "sw-3")
	_, _, view2 := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "")
	var newPID string
	for _, p := range view2["pending"].([]any) {
		pm := p.(map[string]any)
		if pm["slot_id"] == "patient_consent" {
			newPID = pm["id"].(string)
		}
	}
	if newPID == "" {
		t.Fatal("patient consent should be pending after switch to letter")
	}
	status, _, blocked := env.do(t, "POST", fmt.Sprintf("/api/cases/%s/pending/%s/cleanup", SeedCaseID, newPID),
		map[string]any{"confirm": true}, "clean-direct")
	if status != 409 {
		t.Fatalf("direct confirm without request status = %d body=%v", status, blocked)
	}
	if blocked["error"].(map[string]any)["code"] != "CONFIRMATION_REQUIRED" {
		t.Fatalf("unexpected error: %v", blocked["error"])
	}
}

func TestHTTPSupplementReopenWiring(t *testing.T) {
	env := newTestEnv(t)
	env.uploadJSON(t, SeedCaseID, "ethics_approval", "ethics.pdf", "x", "u1", 0)
	env.uploadJSON(t, SeedCaseID, "conflict_interest", "coi.pdf", "y", "u2", 0)
	status, _, supp := env.do(t, "POST", "/api/cases/"+SeedCaseID+"/supplement",
		map[string]any{"request_id": "sup-1", "note": "首轮补充"}, "sup-1")
	if status != 200 {
		t.Fatalf("supplement = %d %s", status, mustJSON(supp))
	}
	round := supp["round"].(map[string]any)
	reopened := round["reopened"].([]any)
	if len(reopened) != 2 || reopened[0] != "decl_ethics" || reopened[1] != "decl_conflict" {
		t.Fatalf("reopened = %v", reopened)
	}
	// Confirm the two reopened declarations via HTTP.
	for _, decl := range []string{"decl_ethics", "decl_conflict"} {
		st, _, _ := env.do(t, "POST", fmt.Sprintf("/api/cases/%s/declarations/%s/confirm", SeedCaseID, decl),
			map[string]any{"by": "林晓", "request_id": "c-" + decl}, "c-"+decl)
		if st != 200 {
			t.Fatalf("confirm %s status %d", decl, st)
		}
	}
}

func TestHTTPSubmitGatingAndSuccess(t *testing.T) {
	env := newTestEnv(t)
	// Seed letter case has nothing uploaded.
	status, _, blocked := env.do(t, "POST", "/api/cases/PUB-2026-0036/submit",
		map[string]any{"by": "赵启明"}, "sub-bad")
	if status != 409 {
		t.Fatalf("empty letter submit status = %d", status)
	}
	if blocked["error"].(map[string]any)["code"] != "CHECKLIST_INCOMPLETE" {
		t.Fatalf("error = %v", blocked["error"])
	}
	if blocked["checklist"] == nil {
		t.Fatal("409 must return the current checklist")
	}

	// Drive the research seed to completion over HTTP.
	for _, up := range []struct{ slot, name string }{
		{"ethics_approval", "ethics.pdf"},
		{"conflict_interest", "coi.pdf"},
		{"author_contribution", "contrib.docx"},
		{"data_file", "data.zip"},
	} {
		env.uploadJSON(t, SeedCaseID, up.slot, up.name, "bytes-"+up.slot, "up-"+up.slot, 0)
	}
	env.do(t, "POST", "/api/cases/"+SeedCaseID+"/supplement", map[string]any{"request_id": "sup"}, "sup")
	for _, decl := range []string{"decl_ethics", "decl_conflict", "decl_author", "decl_data"} {
		env.do(t, "POST", fmt.Sprintf("/api/cases/%s/declarations/%s/confirm", SeedCaseID, decl),
			map[string]any{"request_id": "cf-" + decl}, "cf-"+decl)
	}
	status, _, ok := env.do(t, "POST", "/api/cases/"+SeedCaseID+"/submit",
		map[string]any{"by": "林晓", "request_id": "sub-ok"}, "sub-ok")
	if status != 200 {
		t.Fatalf("final submit = %d %s", status, mustJSON(ok))
	}
	sub := ok["submission"].(map[string]any)
	manifest := sub["manifest"].(map[string]any)
	materials := manifest["materials"].([]any)
	if len(materials) != 6 {
		t.Fatalf("manifest materials = %d", len(materials))
	}
	// Checklist and manifest must agree on slot ids.
	_, _, view := env.do(t, "GET", "/api/cases/"+SeedCaseID, nil, "")
	clItems := view["checklist"].(map[string]any)["items"].([]any)
	var checklistAttach []string
	for _, it := range clItems {
		row := it.(map[string]any)
		if row["kind"] == "attachment" && row["satisfied"] == true {
			checklistAttach = append(checklistAttach, row["id"].(string))
		}
	}
	var manifestSlots []string
	for _, m := range materials {
		manifestSlots = append(manifestSlots, m.(map[string]any)["slot_id"].(string))
	}
	if fmt.Sprint(checklistAttach) != fmt.Sprint(manifestSlots) {
		t.Fatalf("checklist satisfied attachments %v != manifest %v", checklistAttach, manifestSlots)
	}
}

func TestHTTPCreateCaseFromSource(t *testing.T) {
	env := newTestEnv(t)
	status, _, created := env.do(t, "POST", "/api/cases", map[string]any{
		"source_id": SeedSourceID, "article_type": "research", "by": "测试",
	}, "create-1")
	if status != 201 {
		t.Fatalf("create = %d %s", status, mustJSON(created))
	}
	c := created
	if c["title"] != "面向城市交通的时空图神经网络预测研究" {
		t.Fatalf("title from source snapshot = %v", c["title"])
	}
	if c["id"] == SeedCaseID {
		t.Fatal("new case needs a new id")
	}
}
