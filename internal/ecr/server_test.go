package ecr

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func newTestServer() *Server {
	return NewServer(DefaultConfig(), NewStore(), nil)
}

func validPayload(changeType string) SubmitPayload {
	fields := map[string]string{
		"title": "测试变更", "applicant": "张三", "department": "研发部",
		"changeObject": "P-1001", "reason": "客户要求",
	}
	switch changeType {
	case "design":
		fields["drawingNo"] = "DWG-1"
		fields["drawingVersion"] = "A/2"
		fields["changeContent"] = "尺寸调整"
		fields["impactAnalysis"] = "无负面影响"
		fields["evDrawing"] = "DWG-1 A/2 已上传"
		fields["evCalc"] = "CALC-9 已上传"
	case "process":
		fields["processRoute"] = "车-铣"
		fields["newRoute"] = "车-铣-磨"
		fields["taktImpact"] = "无影响"
		fields["evProcessCard"] = "工艺卡 v3"
		fields["evTrial"] = "试生产记录 #7"
	case "material":
		fields["oldMaterial"] = "M-OLD"
		fields["newMaterial"] = "M-NEW"
		fields["inventoryStrategy"] = "用完旧料"
		fields["supplierQualify"] = "已认证"
		fields["evCompare"] = "承认书"
		fields["evSample"] = "检验报告"
	}
	return SubmitPayload{ChangeType: changeType, ObjectKey: ObjectKey(changeType, "P-1001"),
		Fields: fields, Steps: map[string]string{}, HistoryNotes: []HistoryNote{}}
}

func do(t *testing.T, server *Server, method, path string, body any, headers map[string]string) *httptest.ResponseRecorder {
	t.Helper()
	var reader *bytes.Reader
	if body != nil {
		raw, _ := json.Marshal(body)
		reader = bytes.NewReader(raw)
	} else {
		reader = bytes.NewReader(nil)
	}
	req := httptest.NewRequest(method, path, reader)
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	rec := httptest.NewRecorder()
	server.ServeHTTP(rec, req)
	return rec
}

func TestRetryThenIdempotentReplay(t *testing.T) {
	server := newTestServer()
	payload := validPayload("design")
	headers := map[string]string{
		"X-Idempotency-Key": "idem-1", "X-Simulate-Fail": "2",
	}

	first := do(t, server, http.MethodPost, "/api/records", payload, headers)
	if first.Code != http.StatusServiceUnavailable {
		t.Fatalf("first attempt = %d, want 503", first.Code)
	}
	second := do(t, server, http.MethodPost, "/api/records", payload, headers)
	if second.Code != http.StatusServiceUnavailable {
		t.Fatalf("second attempt = %d, want 503", second.Code)
	}
	third := do(t, server, http.MethodPost, "/api/records", payload, headers)
	if third.Code != http.StatusCreated {
		t.Fatalf("third attempt = %d, want 201, body %s", third.Code, third.Body.String())
	}

	replay := do(t, server, http.MethodPost, "/api/records", payload, headers)
	if replay.Code != http.StatusOK || replay.Header().Get("X-Idempotent-Replay") != "true" {
		t.Fatalf("replay = %d header %q, want 200 replay=true", replay.Code,
			replay.Header().Get("X-Idempotent-Replay"))
	}
	if records := server.store.List(); len(records) != 1 {
		t.Fatalf("store size = %d, want 1 (retry must not duplicate)", len(records))
	}
}

func TestRecoveryAreaFieldRejected(t *testing.T) {
	server := newTestServer()
	payload := validPayload("design")
	// drawingNo belongs to design; material-specific keys are recovery data.
	payload.Fields["oldMaterial"] = "M-OLD"
	payload.Fields["evCompare"] = "承认书"
	rec := do(t, server, http.MethodPost, "/api/records", payload, nil)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("status = %d, want 400", rec.Code)
	}
	var problem map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	rejected, _ := problem["rejectedKeys"].([]any)
	if len(rejected) != 2 {
		t.Fatalf("rejectedKeys = %v, want 2 entries", rejected)
	}
	if !strings.Contains(rec.Body.String(), "oldMaterial") ||
		!strings.Contains(rec.Body.String(), "evCompare") {
		t.Fatalf("rejected keys not reported: %s", rec.Body.String())
	}
}

func TestVersionConflictAndSuccessfulCompare(t *testing.T) {
	server := newTestServer()
	created := do(t, server, http.MethodPost, "/api/records", validPayload("process"),
		map[string]string{"X-Idempotency-Key": "idem-v"})
	var record Record
	if err := json.Unmarshal(created.Body.Bytes(), &record); err != nil {
		t.Fatal(err)
	}

	stale := validPayload("process")
	stale.BaseVersion = record.Version
	stale.Fields["newRoute"] = "车-铣-磨-清洗"
	ok := do(t, server, http.MethodPut, "/api/records/"+record.ID, stale, nil)
	if ok.Code != http.StatusOK {
		t.Fatalf("matching version update = %d, want 200", ok.Code)
	}

	conflict := do(t, server, http.MethodPut, "/api/records/"+record.ID, stale, nil)
	if conflict.Code != http.StatusConflict {
		t.Fatalf("stale update = %d, want 409", conflict.Code)
	}
	if conflict.Header().Get("X-Stored-Version") != "2" {
		t.Fatalf("stored version header = %q, want 2",
			conflict.Header().Get("X-Stored-Version"))
	}

	stale.BaseVersion = 2
	stale.Fields["newRoute"] = "车-铣-磨-清洗-包装"
	recovered := do(t, server, http.MethodPut, "/api/records/"+record.ID, stale, nil)
	if recovered.Code != http.StatusOK {
		t.Fatalf("re-based update = %d, want 200", recovered.Code)
	}
}
