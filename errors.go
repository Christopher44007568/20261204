package research

import "errors"

var (
	ErrNotFound        = errors.New("not found")
	ErrValidation      = errors.New("validation error")
	ErrConflict        = errors.New("conflict")
	ErrSourceDeleted   = errors.New("source has been deleted")
	ErrEvidenceDeleted = errors.New("evidence has been deleted")
	ErrNoEvidence      = errors.New("conclusion has no active evidence")
)

type codedError struct {
	code string
	err  error
}

func (e *codedError) Error() string { return e.err.Error() }
func (e *codedError) Unwrap() error { return e.err }

func validationError(err error) error {
	return &codedError{code: "VALIDATION_ERROR", err: err}
}

func notFoundError(err error) error {
	return &codedError{code: "NOT_FOUND", err: err}
}

func sourceDeletedError(err error) error {
	return &codedError{code: "SOURCE_DELETED", err: err}
}

func evidenceDeletedError(err error) error {
	return &codedError{code: "EVIDENCE_DELETED", err: err}
}

func noEvidenceError(err error) error {
	return &codedError{code: "NO_EVIDENCE", err: err}
}

func ErrorCode(err error) string {
	var coded *codedError
	if errors.As(err, &coded) {
		return coded.code
	}
	return ""
}
