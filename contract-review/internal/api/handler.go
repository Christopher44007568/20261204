package api

import (
	"embed"
	"encoding/json"
	"errors"
	"io/fs"
	"net/http"
	"strings"

	"contractreview/internal/scenarios"
	"contractreview/internal/service"
	"contractreview/internal/store"
)

// Handler HTTP 接口聚合
type Handler struct {
	svc   *service.Service
	webFS embed.FS
}

func New(svc *service.Service, webFS embed.FS) *Handler {
	return &Handler{svc: svc, webFS: webFS}
}

// Router 注册全部路由
func (h *Handler) Router() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/scenarios", h.listScenarios)
	mux.HandleFunc("GET /api/scenarios/{key}", h.previewScenario)
	mux.HandleFunc("POST /api/scenarios/{key}/play", h.playScenario)

	mux.HandleFunc("POST /api/contracts", h.createContract)
	mux.HandleFunc("GET /api/contracts", h.listContracts)
	mux.HandleFunc("GET /api/contracts/{id}", h.getContract)
	mux.HandleFunc("POST /api/contracts/{id}/reaccept", h.reaccept)

	mux.HandleFunc("GET /api/tasks/{id}", h.getTask)
	mux.HandleFunc("POST /api/tasks/{id}/start", h.start)
	mux.HandleFunc("POST /api/tasks/{id}/materials", h.submitMaterials)
	mux.HandleFunc("POST /api/tasks/{id}/review", h.review)
	mux.HandleFunc("POST /api/tasks/{id}/supplement", h.requestSupplement)
	mux.HandleFunc("POST /api/tasks/{id}/supplement/resume", h.resumeSupplement)
	mux.HandleFunc("POST /api/tasks/{id}/return", h.returnTask)
	mux.HandleFunc("POST /api/tasks/{id}/reenter", h.reenter)
	mux.HandleFunc("POST /api/tasks/{id}/cancel", h.cancel)
	mux.HandleFunc("POST /api/tasks/{id}/resume", h.resume)
	mux.HandleFunc("POST /api/tasks/{id}/terminate", h.terminate)

	mux.HandleFunc("GET /api/health", func(w http.ResponseWriter, _ *http.Request) {
		writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
	})

	// 静态前端（embed）
	static, err := fs.Sub(h.webFS, "web")
	if err == nil {
		mux.Handle("GET /", http.FileServer(http.FS(static)))
	}
	return mux
}

func (h *Handler) listScenarios(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, scenarios.List())
}

func (h *Handler) previewScenario(w http.ResponseWriter, r *http.Request) {
	sc, result, err := h.svc.ScenarioPreview(r.PathValue("key"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"scenario": sc, "rule": result})
}

func (h *Handler) playScenario(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.PlayScenario(r.PathValue("key"), actorFrom(r, req, "场景机器人"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task, "note": "场景脚本已完整执行，可在历史中查看每一步"})
}

func (h *Handler) createContract(w http.ResponseWriter, r *http.Request) {
	var in service.CreateContractInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	contract, task, err := h.svc.CreateContract(in, headerActor(r, "受理员"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"contract": contract, "task": task})
}

func (h *Handler) listContracts(w http.ResponseWriter, _ *http.Request) {
	writeJSON(w, http.StatusOK, h.svc.ListContracts())
}

func (h *Handler) getContract(w http.ResponseWriter, r *http.Request) {
	view, err := h.svc.GetContract(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

func (h *Handler) reaccept(w http.ResponseWriter, r *http.Request) {
	var in service.ReacceptInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	task, err := h.svc.Reaccept(r.PathValue("id"), in, headerActor(r, "受理员"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusCreated, map[string]any{"task": task})
}

func (h *Handler) getTask(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.GetTask(r.PathValue("id"))
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, task)
}

func (h *Handler) start(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.Start(r.PathValue("id"), headerActor(r, "受理员"))
	respondTask(w, task, err)
}

type materialsReq struct {
	Codes    []string `json:"codes"`
	FileName string   `json:"fileName"`
}

func (h *Handler) submitMaterials(w http.ResponseWriter, r *http.Request) {
	var req materialsReq
	if err := decodeJSON(r, &req); err != nil {
		writeError(w, err)
		return
	}
	task, err := h.svc.SubmitMaterials(r.PathValue("id"), req.Codes, headerActor(r, "受理员"), req.FileName)
	respondTask(w, task, err)
}

func (h *Handler) review(w http.ResponseWriter, r *http.Request) {
	var in service.ReviewInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, err)
		return
	}
	task, err := h.svc.ReviewStep(r.PathValue("id"), in, headerActor(r, "审查员"))
	respondTask(w, task, err)
}

type commentReq struct {
	Comment string `json:"comment"`
}

func (h *Handler) requestSupplement(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.RequestSupplement(r.PathValue("id"), actorFrom(r, req, "审查员"), req.Comment)
	respondTask(w, task, err)
}

func (h *Handler) resumeSupplement(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.ResumeSupplement(r.PathValue("id"), headerActor(r, "受理员"))
	respondTask(w, task, err)
}

func (h *Handler) returnTask(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.ReturnTask(r.PathValue("id"), actorFrom(r, req, "审查员"), req.Comment)
	respondTask(w, task, err)
}

func (h *Handler) reenter(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.ReenterTask(r.PathValue("id"), actorFrom(r, req, "受理员"), req.Comment)
	respondTask(w, task, err)
}

func (h *Handler) cancel(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.CancelTask(r.PathValue("id"), actorFrom(r, req, "用户"), req.Comment)
	respondTask(w, task, err)
}

func (h *Handler) resume(w http.ResponseWriter, r *http.Request) {
	task, err := h.svc.ResumeTask(r.PathValue("id"), headerActor(r, "用户"))
	respondTask(w, task, err)
}

func (h *Handler) terminate(w http.ResponseWriter, r *http.Request) {
	req := decodeOrEmpty(r)
	task, err := h.svc.Terminate(r.PathValue("id"), actorFrom(r, req, "用户"), req.Comment)
	respondTask(w, task, err)
}

func respondTask(w http.ResponseWriter, task any, err error) {
	if err != nil {
		writeError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"task": task})
}

type actorRequest struct {
	Actor   string `json:"actor"`
	Comment string `json:"comment"`
}

func decodeOrEmpty(r *http.Request) actorRequest {
	var req actorRequest
	_ = decodeJSON(r, &req)
	return req
}

func headerActor(r *http.Request, fallback string) string {
	actor := r.Header.Get("X-Actor")
	if strings.TrimSpace(actor) != "" {
		return actor
	}
	return fallback
}

func actorFrom(r *http.Request, req actorRequest, fallback string) string {
	actor := r.Header.Get("X-Actor")
	if strings.TrimSpace(actor) != "" {
		return actor
	}
	if strings.TrimSpace(req.Actor) != "" {
		return req.Actor
	}
	return fallback
}

func decodeJSON(r *http.Request, dst any) error {
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(dst); err != nil {
		if err.Error() == "EOF" {
			return nil
		}
		return err
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func writeError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	switch {
	case errors.Is(err, service.ErrReadOnly):
		status = http.StatusConflict
	case errors.Is(err, service.ErrInvalidState):
		status = http.StatusConflict
	case errors.Is(err, service.ErrValidation):
		status = http.StatusBadRequest
	case errors.Is(err, store.ErrNotFound):
		status = http.StatusNotFound
	}
	writeJSON(w, status, map[string]any{"error": err.Error(), "status": status})
}
