package research

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
)

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

func decodeJSON(r *http.Request, target any) error {
	defer r.Body.Close()
	data, err := io.ReadAll(io.LimitReader(r.Body, 2<<20))
	if err != nil {
		return validationError(err)
	}
	if len(data) == 0 {
		return nil
	}
	if err := json.Unmarshal(data, target); err != nil {
		return validationError(err)
	}
	return nil
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func writeServiceError(w http.ResponseWriter, err error) {
	status := http.StatusInternalServerError
	code := ErrorCode(err)
	switch {
	case errors.Is(err, ErrNotFound):
		status, code = http.StatusNotFound, "NOT_FOUND"
	case errors.Is(err, ErrValidation):
		status, code = http.StatusBadRequest, "VALIDATION_ERROR"
	case errors.Is(err, ErrConflict):
		status, code = http.StatusConflict, "CONFLICT"
	case errors.Is(err, ErrSourceDeleted):
		status, code = http.StatusConflict, "SOURCE_DELETED"
	case errors.Is(err, ErrEvidenceDeleted):
		status, code = http.StatusConflict, "EVIDENCE_DELETED"
	case errors.Is(err, ErrNoEvidence):
		status, code = http.StatusUnprocessableEntity, "NO_EVIDENCE"
	}
	if code == "" {
		code = "INTERNAL_ERROR"
	}
	var body errorBody
	body.Error.Code = code
	body.Error.Message = err.Error()
	writeJSON(w, status, body)
}
