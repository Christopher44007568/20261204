package research

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestHTTPEvidenceFlowAndReport(t *testing.T) {
	service, clock := newTestService()
	server := httptest.NewServer(NewAPI(service).Handler())
	defer server.Close()

	study := requestJSON[Study](t, http.MethodPost, server.URL+"/api/studies", StudyInput{
		BusinessKey: "WEB-100", Name: "Web evidence flow", Competitor: "Acme",
	}, http.StatusCreated)
	source := requestJSON[Source](t, http.MethodPost, server.URL+"/api/sources", SourceInput{
		BusinessKey: "WEB-SRC-100", Title: "Pricing page", Version: "v5",
	}, http.StatusCreated)
	evidence := requestJSON[Evidence](t, http.MethodPost,
		server.URL+"/api/studies/"+study.ID+"/evidence", AddEvidenceInput{
			Observation: "Annual discount is 20 percent", SourceIDs: []string{source.ID},
			ObservedAt: clock.Now(), Freshness: FreshnessFresh,
		}, http.StatusCreated)
	conclusion := requestJSON[Conclusion](t, http.MethodPost,
		server.URL+"/api/studies/"+study.ID+"/conclusions", ConclusionInput{
			Text:        "Acme offers a 20 percent annual discount",
			EvidenceIDs: []string{evidence.ID},
		}, http.StatusCreated)
	confirmed := requestJSON[Conclusion](t, http.MethodPost,
		server.URL+"/api/conclusions/"+conclusion.ID+"/confirm",
		ConfirmConclusionInput{Reviewer: "alice"}, http.StatusOK)
	if confirmed.Status != ConclusionConfirmed {
		t.Fatalf("conclusion was not confirmed: %+v", confirmed)
	}
	report := requestJSON[Report](t, http.MethodGet,
		server.URL+"/api/studies/"+study.ID+"/report", nil, http.StatusOK)
	if len(report.Conclusions) != 1 || len(report.Conclusions[0].SourceChain) != 1 {
		t.Fatalf("report did not preserve source chain: %+v", report)
	}
}

func TestHTTPBusinessKeySampleAndBatch(t *testing.T) {
	service, clock := newTestService()
	server := httptest.NewServer(NewAPI(service).Handler())
	defer server.Close()

	sample := requestJSON[ResponseSample](t, http.MethodPost, server.URL+"/api/samples", ResponseSample{
		BusinessKey: "CMP-700", SourceID: "source-1", SourceVersion: "v2",
		Payload: map[string]any{"price": 42}, Metadata: map[string]string{"unit": "USD"},
	}, http.StatusCreated)
	if sample.SourceVersion != "v2" {
		t.Fatalf("sample metadata not retained: %+v", sample)
	}
	read := requestJSON[ResponseSample](t, http.MethodGet,
		server.URL+"/api/samples/CMP-700", nil, http.StatusOK)
	if read.Metadata["unit"] != "USD" {
		t.Fatalf("sample lookup by business key lost metadata: %+v", read)
	}

	batch := requestJSON[BatchResult](t, http.MethodPost, server.URL+"/api/batch", BatchRequest{
		Records: []BatchRecord{
			{ID: "late", BusinessKey: "CMP-700", SourceVersion: "v3",
				ReceivedAt: clock.Now()},
			{ID: "final", BusinessKey: "CMP-700", SourceVersion: "v4",
				ReceivedAt: clock.Now(), Final: true},
		},
	}, http.StatusOK)
	if len(batch.Records) != 2 || !batch.Records[1].Confirmed {
		t.Fatalf("batch wrapper was not processed: %+v", batch)
	}
}

func requestJSON[T any](t *testing.T, method, url string, body any, wantStatus int) T {
	t.Helper()
	var payload []byte
	if body != nil {
		var err error
		payload, err = json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
	}
	request, err := http.NewRequest(method, url, bytes.NewReader(payload))
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != wantStatus {
		var errorPayload any
		_ = json.NewDecoder(response.Body).Decode(&errorPayload)
		t.Fatalf("%s %s status = %d, want %d, body=%v", method, url, response.StatusCode, wantStatus, errorPayload)
	}
	var decoded T
	if err := json.NewDecoder(response.Body).Decode(&decoded); err != nil {
		t.Fatal(err)
	}
	return decoded
}
