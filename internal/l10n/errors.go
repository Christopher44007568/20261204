package l10n

import (
	"errors"
	"fmt"
)

// ValidationError represents a permanent, non-retriable caller error (HTTP 400).
type ValidationError struct{ Msg string }

func (e *ValidationError) Error() string { return e.Msg }

// ConflictError represents a state conflict that is not retriable (HTTP 409).
type ConflictError struct{ Msg string }

func (e *ConflictError) Error() string { return e.Msg }

// TransientError represents a temporary failure that a client may retry (HTTP 503).
type TransientError struct{ Msg string }

func (e *TransientError) Error() string { return e.Msg }

func validation(format string, a ...any) error {
	return &ValidationError{Msg: fmt.Sprintf(format, a...)}
}
func conflict(format string, a ...any) error {
	return &ConflictError{Msg: fmt.Sprintf(format, a...)}
}
func transient(format string, a ...any) error {
	return &TransientError{Msg: fmt.Sprintf(format, a...)}
}

// IsRetriable reports whether err is a temporary failure safe to retry.
func IsRetriable(err error) bool {
	var t *TransientError
	return errors.As(err, &t)
}
