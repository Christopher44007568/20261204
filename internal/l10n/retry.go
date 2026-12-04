package l10n

import (
	"time"
)

// RetryConfig controls the retry policy.
type RetryConfig struct {
	MaxAttempts int           // total attempts including the first
	BaseDelay   time.Duration // delay before the first retry
	MaxDelay    time.Duration // cap on any single delay
	Sleep       func(time.Duration)
}

// DefaultRetryConfig retries up to 3 times with capped exponential backoff.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{
		MaxAttempts: 3,
		BaseDelay:   50 * time.Millisecond,
		MaxDelay:    time.Second,
		Sleep:       time.Sleep,
	}
}

// Retry executes op until it succeeds, returns a permanent error, or the
// attempt budget is exhausted. Only retriable (transient) errors are retried,
// which makes it safe to re-verify idempotent sign-off operations.
func Retry(cfg RetryConfig, op func(attempt int) error) error {
	if cfg.MaxAttempts < 1 {
		cfg.MaxAttempts = 1
	}
	sleep := cfg.Sleep
	if sleep == nil {
		sleep = time.Sleep
	}
	var err error
	for attempt := 1; attempt <= cfg.MaxAttempts; attempt++ {
		err = op(attempt)
		if err == nil {
			return nil
		}
		if !IsRetriable(err) || attempt == cfg.MaxAttempts {
			return err
		}
		delay := backoff(cfg.BaseDelay, cfg.MaxDelay, attempt)
		sleep(delay)
	}
	return err
}

func backoff(base, max time.Duration, attempt int) time.Duration {
	if base <= 0 {
		return 0
	}
	d := base
	for i := 1; i < attempt; i++ {
		d *= 2
		if max > 0 && d > max {
			return max
		}
	}
	if max > 0 && d > max {
		return max
	}
	return d
}

// RetryResult runs a value-returning operation under the same policy.
func RetryResult[T any](cfg RetryConfig, op func(attempt int) (T, error)) (T, error) {
	var zero T
	var result T
	err := Retry(cfg, func(attempt int) error {
		v, err := op(attempt)
		if err == nil {
			result = v
		}
		return err
	})
	if err != nil {
		return zero, err
	}
	return result, nil
}
