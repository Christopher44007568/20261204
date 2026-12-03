package domain

import "errors"

var (
	ErrNotFound            = errors.New("domain: object not found")
	ErrAlreadyExists       = errors.New("domain: object already exists")
	ErrInvalidState        = errors.New("domain: illegal state transition")
	ErrActivityNotReady    = errors.New("domain: activity cannot close: open tasks or missing review evidence")
	ErrEvidenceExpired     = errors.New("domain: evidence is expired")
	ErrTaskStillReferenced = errors.New("domain: task is still referenced and must be detached first")
)
