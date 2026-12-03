package loan

import "errors"

// Sentinel errors model the failure modes of the loan workflow. Callers
// (including the HTTP layer) use errors.Is to map them to stable statuses;
// the service never substitutes fabricated default data for these failures.
var (
	ErrNotFound         = errors.New("loan: application not found")
	ErrConflict         = errors.New("loan: stale base version, application changed since the request was built")
	ErrValidation       = errors.New("loan: invalid request")
	ErrState            = errors.New("loan: operation not allowed in current application state")
	ErrNoDraft          = errors.New("loan: no staged draft to cancel or commit")
	ErrDuplicateExhibit = errors.New("loan: exhibit already present in application")
	ErrRecoveryBlocked  = errors.New("loan: operation parked in recovery queue because a dependency cannot be satisfied")
	ErrRecoveryDone     = errors.New("loan: recovery task already processed")
)
