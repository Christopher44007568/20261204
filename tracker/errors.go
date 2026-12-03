package tracker

import "fmt"
import "recttrack/domain"

func notFoundError(kind, id string) error {
	return fmt.Errorf("%w: %s %q", domain.ErrNotFound, kind, id)
}

func dupError(kind, id string) error {
	return fmt.Errorf("%w: %s %q", domain.ErrAlreadyExists, kind, id)
}

func invalidError(detail string) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidState, detail)
}

func invalidTransitionError(detail string) error {
	return fmt.Errorf("%w: %s", domain.ErrInvalidState, detail)
}
