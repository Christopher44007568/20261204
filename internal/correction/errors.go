package correction

import "fmt"

// ServiceError carries an HTTP-like status so the handler can map domain
// failures onto bounded, explicit response codes.
type ServiceError struct {
	Status  int
	Message string
}

func (e *ServiceError) Error() string { return e.Message }

func badRequest(format string, args ...any) error {
	return &ServiceError{Status: 400, Message: fmt.Sprintf(format, args...)}
}

func conflictError(format string, args ...any) error {
	return &ServiceError{Status: 409, Message: fmt.Sprintf(format, args...)}
}

func notFound(format string, args ...any) error {
	return &ServiceError{Status: 404, Message: fmt.Sprintf(format, args...)}
}

var validErrorTypes = map[ErrorType]bool{
	ErrorTypo:        true,
	ErrorFactual:     true,
	ErrorAttribution: true,
	ErrorFormatting:  true,
	ErrorOmission:    true,
}

const (
	maxCorrectText = 2000
	maxPlan        = 1000
	maxLabel       = 100
	maxDraftText   = 2000
)
