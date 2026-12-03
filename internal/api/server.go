package api

import (
	"encoding/json"
	"net/http"
	"strings"

	"procurement-compliance/internal/contract"
	"procurement-compliance/internal/rules"
)

// Server 聚合问卷规则引擎与采购合同环节模拟存储。
type Server struct {
	contractStore *contract.Store
	staticDir     string
}

// NewServer 构造 HTTP 服务；staticDir 为空时仅提供 API。
func NewServer(store *contract.Store, staticDir string) *Server {
	return &Server{contractStore: store, staticDir: staticDir}
}

// Handler 注册全部样例接口与静态资源路由。
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/health", s.handleHealth)
	mux.HandleFunc("GET /api/rules/catalog", s.handleCatalog)
	mux.HandleFunc("POST /api/rules/evaluate", s.handleEvaluate)
	mux.HandleFunc("POST /api/rules/submit", s.handleSubmit)

	mux.HandleFunc("GET /api/contracts/business-keys", s.handleBusinessKeys)
	mux.HandleFunc("GET /api/contracts/{businessKey}", s.handleGetContract)
	mux.HandleFunc("POST /api/contracts/{businessKey}/filter", s.handleFilter)
	mux.HandleFunc("POST /api/contracts/{businessKey}/lines/{lineID}/status", s.handleLineStatus)
	mux.HandleFunc("POST /api/contracts/{businessKey}/checkpoints", s.handleCreateCheckpoint)
	mux.HandleFunc("GET /api/contracts/{businessKey}/checkpoints", s.handleListCheckpoints)
	mux.HandleFunc("POST /api/contracts/{businessKey}/rollback/{checkpointID}", s.handleRollback)

	if s.staticDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(s.staticDir)))
	}
	return mux
}

func (s *Server) handleHealth(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func (s *Server) handleCatalog(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{
		"items":            rules.Catalog,
		"amountThresholds": map[string]float64{"l2": rules.AmountThresholdL2, "l3": rules.AmountThresholdL3},
		"scoreThresholds":  map[string]int{"l2": rules.ScoreThresholdL2, "l3": rules.ScoreThresholdL3},
	})
}

func (s *Server) handleEvaluate(w http.ResponseWriter, r *http.Request) {
	var req rules.EvaluateRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules.Evaluate(req))
}

func (s *Server) handleSubmit(w http.ResponseWriter, r *http.Request) {
	var req rules.SubmitRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, rules.ValidateSubmit(req))
}

func (s *Server) handleBusinessKeys(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, map[string]any{"businessKeys": s.contractStore.ListBusinessKeys()})
}

func (s *Server) handleGetContract(w http.ResponseWriter, r *http.Request) {
	record, err := s.contractStore.GetRecord(r.PathValue("businessKey"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleFilter(w http.ResponseWriter, r *http.Request) {
	var req contract.FilterRequest
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	view, err := s.contractStore.Filter(r.PathValue("businessKey"), req)
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (s *Server) handleLineStatus(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Status string `json:"status"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	record, err := s.contractStore.UpdateLineStatus(
		r.PathValue("businessKey"), r.PathValue("lineID"), body.Status)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, record)
}

func (s *Server) handleCreateCheckpoint(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Note string `json:"note"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	checkpoint, err := s.contractStore.CreateCheckpoint(r.PathValue("businessKey"), body.Note)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusCreated, checkpoint)
}

func (s *Server) handleListCheckpoints(w http.ResponseWriter, r *http.Request) {
	checkpoints, err := s.contractStore.ListCheckpoints(r.PathValue("businessKey"))
	if err != nil {
		writeError(w, http.StatusNotFound, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"checkpoints": checkpoints})
}

func (s *Server) handleRollback(w http.ResponseWriter, r *http.Request) {
	result, err := s.contractStore.Rollback(
		r.PathValue("businessKey"), r.PathValue("checkpointID"))
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, result)
}

func decodeJSON(r *http.Request, target any) error {
	decoder := json.NewDecoder(r.Body)
	decoder.DisallowUnknownFields()
	return decoder.Decode(target)
}

func writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": strings.TrimSpace(message)})
}
