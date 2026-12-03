package research

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
)

type API struct {
	Service *Service
}

func NewAPI(service *Service) *API {
	if service == nil {
		service = NewService()
	}
	return &API{Service: service}
}

func (a *API) Handler() http.Handler {
	mux := http.NewServeMux()
	a.Register(mux)
	return mux
}

func (a *API) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /healthz", a.health)
	mux.HandleFunc("GET /api/health", a.health)

	mux.HandleFunc("POST /api/studies", a.createStudy)
	mux.HandleFunc("GET /api/studies", a.listStudies)
	mux.HandleFunc("GET /api/studies/{id}", a.getStudy)
	mux.HandleFunc("GET /api/studies/{id}/history", a.listHistory)
	mux.HandleFunc("GET /api/studies/{id}/report", a.exportReport)
	mux.HandleFunc("POST /api/studies/{id}/sources", a.addSource)
	mux.HandleFunc("GET /api/studies/{id}/evidence", a.listEvidence)
	mux.HandleFunc("POST /api/studies/{id}/evidence", a.addEvidence)
	mux.HandleFunc("GET /api/studies/{id}/conclusions", a.listConclusions)
	mux.HandleFunc("POST /api/studies/{id}/conclusions", a.createConclusion)

	mux.HandleFunc("POST /api/sources", a.addSource)
	mux.HandleFunc("GET /api/sources", a.listSources)
	mux.HandleFunc("GET /api/sources/{id}", a.getSource)
	mux.HandleFunc("DELETE /api/sources/{id}", a.deleteSource)

	mux.HandleFunc("POST /api/evidence", a.addEvidence)
	mux.HandleFunc("GET /api/evidence/{id}", a.getEvidence)
	mux.HandleFunc("PATCH /api/evidence/{id}/freshness", a.setFreshness)
	mux.HandleFunc("PUT /api/evidence/{id}/freshness", a.setFreshness)
	mux.HandleFunc("DELETE /api/evidence/{id}", a.deleteEvidence)

	mux.HandleFunc("POST /api/conclusions", a.createConclusion)
	mux.HandleFunc("GET /api/conclusions/{id}", a.getConclusion)
	mux.HandleFunc("POST /api/conclusions/{id}/evidence", a.attachEvidence)
	mux.HandleFunc("POST /api/conclusions/{id}/confirm", a.confirmConclusion)

	mux.HandleFunc("POST /api/samples", a.putSample)
	mux.HandleFunc("GET /api/samples/{businessKey}", a.getSample)
	mux.HandleFunc("GET /api/responses/{businessKey}", a.getSample)
	mux.HandleFunc("GET /api/failures", a.listFailures)
	mux.HandleFunc("GET /api/failures/{id}", a.getFailure)
	mux.HandleFunc("POST /api/batch", a.processBatch)
	mux.HandleFunc("GET /api/batch/{businessKey}", a.getBatchState)
	mux.HandleFunc("GET /api/export/{businessKey}", a.exportReportByKey)

	mux.HandleFunc("/", a.notFound)
}

func (a *API) health(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (a *API) createStudy(w http.ResponseWriter, r *http.Request) {
	var input StudyInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	study, err := a.Service.CreateStudy(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, study)
}

func (a *API) listStudies(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.Service.ListStudies())
}

func (a *API) getStudy(w http.ResponseWriter, r *http.Request) {
	study, err := a.Service.GetStudy(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, study)
}

func (a *API) listHistory(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Service.ListHistory(r.PathValue("id")))
}

func (a *API) addSource(w http.ResponseWriter, r *http.Request) {
	var input SourceInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	source, err := a.Service.AddSource(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, source)
}

func (a *API) listSources(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, a.Service.ListSources())
}

func (a *API) getSource(w http.ResponseWriter, r *http.Request) {
	source, err := a.Service.GetSource(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, source)
}

func (a *API) deleteSource(w http.ResponseWriter, r *http.Request) {
	result, err := a.Service.DeleteSource(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) addEvidence(w http.ResponseWriter, r *http.Request) {
	var input AddEvidenceInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	if id := r.PathValue("id"); id != "" {
		input.StudyID = id
	}
	evidence, err := a.Service.AddEvidence(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, evidence)
}

func (a *API) listEvidence(w http.ResponseWriter, r *http.Request) {
	items, err := a.Service.ListEvidence(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) getEvidence(w http.ResponseWriter, r *http.Request) {
	evidence, err := a.Service.GetEvidence(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, evidence)
}

func (a *API) deleteEvidence(w http.ResponseWriter, r *http.Request) {
	result, err := a.Service.RemoveEvidence(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) setFreshness(w http.ResponseWriter, r *http.Request) {
	var input FreshnessInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	result, err := a.Service.SetEvidenceFreshness(r.PathValue("id"), input.Freshness)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func (a *API) createConclusion(w http.ResponseWriter, r *http.Request) {
	var input ConclusionInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	if id := r.PathValue("id"); id != "" {
		input.StudyID = id
	}
	conclusion, err := a.Service.CreateConclusion(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, conclusion)
}

func (a *API) listConclusions(w http.ResponseWriter, r *http.Request) {
	items, err := a.Service.ListConclusions(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, items)
}

func (a *API) getConclusion(w http.ResponseWriter, r *http.Request) {
	conclusion, err := a.Service.GetConclusion(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conclusion)
}

func (a *API) attachEvidence(w http.ResponseWriter, r *http.Request) {
	var input AttachEvidenceInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	conclusion, err := a.Service.AttachEvidence(r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conclusion)
}

func (a *API) confirmConclusion(w http.ResponseWriter, r *http.Request) {
	var input ConfirmConclusionInput
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	conclusion, err := a.Service.ConfirmConclusion(r.PathValue("id"), input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, conclusion)
}

func (a *API) exportReport(w http.ResponseWriter, r *http.Request) {
	report, err := a.Service.ExportReport(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (a *API) exportReportByKey(w http.ResponseWriter, r *http.Request) {
	report, err := a.Service.ExportReportForBusinessKey(r.PathValue("businessKey"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, report)
}

func (a *API) putSample(w http.ResponseWriter, r *http.Request) {
	var input ResponseSample
	if err := decodeJSON(r, &input); err != nil {
		writeServiceError(w, err)
		return
	}
	sample, err := a.Service.PutResponseSample(input)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, sample)
}

func (a *API) getSample(w http.ResponseWriter, r *http.Request) {
	sample, err := a.Service.SampleByBusinessKey(strings.TrimSpace(r.PathValue("businessKey")))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, sample)
}

func (a *API) listFailures(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, a.Service.ListCollectionFailures(r.URL.Query().Get("businessKey")))
}

func (a *API) getFailure(w http.ResponseWriter, r *http.Request) {
	failure, err := a.Service.GetCollectionFailure(r.PathValue("id"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, failure)
}

func (a *API) processBatch(w http.ResponseWriter, r *http.Request) {
	var raw json.RawMessage
	if err := decodeJSON(r, &raw); err != nil {
		writeServiceError(w, err)
		return
	}
	records, err := decodeBatchRecords(raw)
	if err != nil {
		writeServiceError(w, validationError(err))
		return
	}
	result, err := a.Service.ProcessBatch(records)
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeBatchRecords(raw json.RawMessage) ([]BatchRecord, error) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil, errors.New("batch records are required")
	}
	if trimmed[0] == '[' {
		var records []BatchRecord
		return records, json.Unmarshal(trimmed, &records)
	}
	var request BatchRequest
	if err := json.Unmarshal(trimmed, &request); err != nil {
		return nil, err
	}
	return request.Records, nil
}

func (a *API) getBatchState(w http.ResponseWriter, r *http.Request) {
	state, err := a.Service.GetBatchState(r.PathValue("businessKey"))
	if err != nil {
		writeServiceError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, state)
}

func (a *API) notFound(w http.ResponseWriter, _ *http.Request) {
	writeServiceError(w, notFoundError(errors.New("route not found")))
}
