package api

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"l10nsignoff/internal/l10n"
)

// Client is a sample Go client that retries transient API failures.
type Client struct {
	BaseURL string
	HTTP    *http.Client
	Retry   l10n.RetryConfig
}

// NewClient builds a client with sane retry defaults.
func NewClient(baseURL string) *Client {
	return &Client{
		BaseURL: baseURL,
		HTTP:    &http.Client{Timeout: 5 * time.Second},
		Retry:   l10n.DefaultRetryConfig(),
	}
}

// Do performs a JSON request, retrying only on retriable (503) responses.
// Because sign-off endpoints are idempotent, re-verifying is safe.
func (c *Client) Do(method, path string, body any, out any) error {
	payload, err := json.Marshal(body)
	if err != nil {
		return &l10n.ValidationError{Msg: "encode request: " + err.Error()}
	}
	cfg := c.Retry
	if cfg.MaxAttempts == 0 {
		cfg = l10n.DefaultRetryConfig()
	}
	return l10n.Retry(cfg, func(attempt int) error {
		req, err := http.NewRequest(method, c.BaseURL+path, bytes.NewReader(payload))
		if err != nil {
			return &l10n.ValidationError{Msg: err.Error()}
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return &l10n.TransientError{Msg: "transport: " + err.Error()}
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		if resp.StatusCode == http.StatusServiceUnavailable {
			return &l10n.TransientError{Msg: fmt.Sprintf("server unavailable (attempt %d)", attempt)}
		}
		if resp.StatusCode >= 400 {
			return apiError(resp.StatusCode, raw)
		}
		if out != nil && len(raw) > 0 {
			if err := json.Unmarshal(raw, out); err != nil {
				return &l10n.ValidationError{Msg: "decode response: " + err.Error()}
			}
		}
		return nil
	})
}

func apiError(status int, raw []byte) error {
	var envelope struct {
		Error string `json:"error"`
	}
	msg := string(raw)
	if json.Unmarshal(raw, &envelope) == nil && envelope.Error != "" {
		msg = envelope.Error
	}
	switch status {
	case http.StatusBadRequest:
		return &l10n.ValidationError{Msg: msg}
	case http.StatusConflict:
		return &l10n.ConflictError{Msg: msg}
	default:
		return &l10n.TransientError{Msg: msg}
	}
}

// SignOff is a convenience wrapper around the idempotent sign-off endpoint.
func (c *Client) SignOff(lang, by string) (l10n.SignOff, error) {
	var so l10n.SignOff
	err := c.Do(http.MethodPost, "/api/signoffs/"+lang, map[string]string{"by": by}, &so)
	return so, err
}

// UpsertSource creates or updates one source text via the sample API.
func (c *Client) UpsertSource(key, text string) (l10n.SourceChangeReport, error) {
	var rep l10n.SourceChangeReport
	err := c.Do(http.MethodPost, "/api/sources", sourceReq{Key: key, Text: text}, &rep)
	return rep, err
}
