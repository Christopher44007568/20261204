package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strconv"
	"time"
)

// APIError carries the structured error body returned by the service.
type APIError struct {
	Status int
	Code   string
	Msg    string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("loan api: status %d (%s): %s", e.Status, e.Code, e.Msg)
}

// RetryConfig bounds local retries. Only transport errors and 5xx/429
// responses are retried; 4xx responses (including version conflicts)
// are returned immediately because retrying them cannot succeed.
type RetryConfig struct {
	MaxAttempts int
	BaseDelay   time.Duration
	MaxDelay    time.Duration
}

// DefaultRetryConfig retries up to three additional times with backoff.
func DefaultRetryConfig() RetryConfig {
	return RetryConfig{MaxAttempts: 4, BaseDelay: 100 * time.Millisecond, MaxDelay: 2 * time.Second}
}

// Client is a small JSON client with transparent, bounded local retries.
type Client struct {
	baseURL string
	http    *http.Client
	retry   RetryConfig
	sleep   func(context.Context, time.Duration) error
}

// NewClient constructs a client for the given base URL.
func NewClient(baseURL string, retry RetryConfig) *Client {
	return &Client{
		baseURL: baseURL,
		http:    &http.Client{Timeout: 10 * time.Second},
		retry:   retry,
		sleep: func(ctx context.Context, d time.Duration) error {
			timer := time.NewTimer(d)
			defer timer.Stop()
			select {
			case <-ctx.Done():
				return ctx.Err()
			case <-timer.C:
				return nil
			}
		},
	}
}

// SubmitResponse mirrors the server's submit/recovery response.
type SubmitResponse struct {
	Blocked bool            `json:"blocked"`
	App     json.RawMessage `json:"application"`
	Task    json.RawMessage `json:"recoveryTask"`
}

func (c *Client) do(ctx context.Context, method, path string, body any, headers map[string]string) (int, []byte, error) {
	var lastErr error
	for attempt := 0; attempt < c.retry.MaxAttempts; attempt++ {
		status, payload, retryable, err := c.attempt(ctx, method, path, body, headers)
		if err == nil {
			return status, payload, nil
		}
		lastErr = err
		if !retryable || attempt == c.retry.MaxAttempts-1 {
			break
		}
		delay := c.backoff(attempt)
		if waitErr := c.sleep(ctx, delay); waitErr != nil {
			return 0, nil, waitErr
		}
	}
	return 0, nil, lastErr
}

func (c *Client) attempt(ctx context.Context, method, path string, body any, headers map[string]string) (int, []byte, bool, error) {
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return 0, nil, false, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, reader)
	if err != nil {
		return 0, nil, false, err
	}
	req.Header.Set("Content-Type", "application/json")
	for key, value := range headers {
		req.Header.Set(key, value)
	}

	resp, err := c.http.Do(req)
	if err != nil {
		// Network failure is safely retryable with an idempotency key.
		return 0, nil, true, err
	}
	defer resp.Body.Close()

	payload, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return 0, nil, true, err
	}
	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return resp.StatusCode, payload, true, parseAPIError(resp.StatusCode, payload)
	}
	if resp.StatusCode >= 400 {
		// Deterministic client/state errors: do not retry.
		return resp.StatusCode, payload, false, parseAPIError(resp.StatusCode, payload)
	}
	return resp.StatusCode, payload, false, nil
}

func (c *Client) backoff(attempt int) time.Duration {
	delay := float64(c.retry.BaseDelay) * math.Pow(2, float64(attempt))
	if time.Duration(delay) > c.retry.MaxDelay {
		return c.retry.MaxDelay
	}
	return time.Duration(delay)
}

func parseAPIError(status int, payload []byte) error {
	apiErr := &APIError{Status: status, Code: "unknown", Msg: string(payload)}
	var structured errorBody
	if json.Unmarshal(payload, &structured) == nil && structured.Error != "" {
		apiErr.Code = structured.Code
		apiErr.Msg = structured.Error
	}
	return apiErr
}

func versionHeader(version int) map[string]string {
	return map[string]string{"X-Base-Version": strconv.Itoa(version)}
}
