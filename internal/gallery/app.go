package gallery

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type Options struct {
	Logger *slog.Logger
	Seed   bool
}

type App struct {
	store  *Store
	logger *slog.Logger
	mux    *http.ServeMux
}

type requestIDKey struct{}

func New(opts Options) *App {
	logger := opts.Logger
	if logger == nil {
		logger = slog.Default()
	}
	a := &App{
		store:  newStore(opts.Seed),
		logger: logger,
		mux:    http.NewServeMux(),
	}
	a.routes()
	return a
}

func (a *App) Store() *Store { return a.store }

func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	requestID := strings.TrimSpace(r.Header.Get("X-Request-ID"))
	if requestID == "" {
		requestID = newID("req_")
	}
	w.Header().Set("X-Request-ID", requestID)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "no-referrer")
	r = r.WithContext(context.WithValue(r.Context(), requestIDKey{}, requestID))

	recorder := &statusRecorder{ResponseWriter: w, status: 200}
	start := time.Now()
	defer func() {
		if recovered := recover(); recovered != nil {
			a.logger.Error("handler panic recovered", "requestId", requestID, "panic", fmt.Sprint(recovered))
			if !recorder.wroteHeader {
				a.writeError(recorder, r, http.StatusInternalServerError, "panic_recovered", "handler panic was recovered", nil)
			}
			a.store.AddEvidence(Evidence{
				RequestID: requestID, Time: time.Now().UTC(), Kind: "panic",
				Method: r.Method, Path: r.URL.Path, Status: 500,
				Code: "panic_recovered", Detail: fmt.Sprint(recovered),
			})
		}
		if strings.HasPrefix(r.URL.Path, "/api/") &&
			r.URL.Path != "/api/evidence" &&
			r.URL.Path != "/api/health" &&
			!strings.HasPrefix(r.URL.Path, "/api/plugins") {
			instanceID := r.PathValue("id")
			a.store.AddEvidence(Evidence{
				RequestID: requestID, Time: time.Now().UTC(), Kind: "http",
				Method: r.Method, Path: r.URL.Path, InstanceID: instanceID,
				Status: recorder.status, LatencyMS: time.Since(start).Milliseconds(),
			})
		}
	}()
	a.mux.ServeHTTP(recorder, r)
}

type statusRecorder struct {
	http.ResponseWriter
	status      int
	wroteHeader bool
}

func (w *statusRecorder) WriteHeader(code int) {
	if w.wroteHeader {
		return
	}
	w.status = code
	w.wroteHeader = true
	w.ResponseWriter.WriteHeader(code)
}

func (w *statusRecorder) Write(p []byte) (int, error) {
	if !w.wroteHeader {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(p)
}

func (w *statusRecorder) Flush() {
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func requestID(r *http.Request) string {
	id, _ := r.Context().Value(requestIDKey{}).(string)
	return id
}

func (a *App) writeJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(payload); err != nil {
		a.logger.Error("encode response", "error", err)
	}
}

type errorBody struct {
	Error errorDetail `json:"error"`
}

type errorDetail struct {
	Code      string            `json:"code"`
	Message   string            `json:"message"`
	Fields    map[string]string `json:"fields,omitempty"`
	RequestID string            `json:"requestId"`
}

func (a *App) writeError(w http.ResponseWriter, r *http.Request, status int, code, message string, fields map[string]string) {
	a.writeJSON(w, status, errorBody{Error: errorDetail{
		Code: code, Message: message, Fields: fields, RequestID: requestID(r),
	}})
}

func (a *App) handleStoreError(w http.ResponseWriter, r *http.Request, err error) {
	var validation *ValidationError
	if errors.As(err, &validation) {
		a.writeError(w, r, http.StatusUnprocessableEntity, validation.Code, validation.Message, validation.Fields)
		return
	}
	var gate *GateError
	if errors.As(err, &gate) {
		a.writeError(w, r, gate.Status, gate.Code, gate.Message, nil)
		return
	}
	a.logger.Error("store operation failed", "requestId", requestID(r), "error", err)
	a.writeError(w, r, http.StatusInternalServerError, "internal_error", "unexpected gallery error", nil)
}

func decodeJSON(r *http.Request, dst any) error {
	defer r.Body.Close()
	limited := io.LimitReader(r.Body, 1<<20)
	dec := json.NewDecoder(limited)
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		if errors.Is(err, io.EOF) {
			return fmt.Errorf("request body is empty")
		}
		return err
	}
	if dec.More() {
		return fmt.Errorf("request body must contain a single JSON object")
	}
	return nil
}

func queryInt(r *http.Request, name string, fallback int) int {
	raw := r.URL.Query().Get(name)
	if raw == "" {
		return fallback
	}
	n, err := strconv.Atoi(raw)
	if err != nil {
		return fallback
	}
	return n
}
