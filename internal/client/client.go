package client

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net/http"
	"strings"
	"sync"
	"time"
)

// Default 限制与退避参数。
const (
	DefaultMaxRetries  = 3
	DefaultBaseBackoff = 50 * time.Millisecond
)

// APIError 是带明确状态的服务端错误。
type APIError struct {
	Status    int
	Code      string
	Message   string
	Retryable bool
	Attempts  int
}

func (e *APIError) Error() string {
	return fmt.Sprintf("a11y client: http %d %s (%s, retryable=%v, attempts=%d)",
		e.Status, e.Code, e.Message, e.Retryable, e.Attempts)
}

// Config 是客户端配置。
type Config struct {
	BaseURL      string
	HTTPClient   *http.Client
	MaxRetries   int
	BaseBackoff  time.Duration
	RetryOnCodes []int
	Sleep        func(time.Duration)
}

// Client 是带失败重试与明确状态的整改计划 HTTP 客户端。
type Client struct {
	cfg     Config
	entries sync.Map
}

// New 创建客户端。
func New(cfg Config) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	if cfg.MaxRetries == 0 {
		cfg.MaxRetries = DefaultMaxRetries
	}
	if cfg.BaseBackoff == 0 {
		cfg.BaseBackoff = DefaultBaseBackoff
	}
	if len(cfg.RetryOnCodes) == 0 {
		cfg.RetryOnCodes = []int{http.StatusServiceUnavailable, http.StatusBadGateway, http.StatusGatewayTimeout, http.StatusRequestTimeout}
	}
	if cfg.Sleep == nil {
		cfg.Sleep = time.Sleep
	}
	return &Client{cfg: cfg}
}

func retryableCode(codes []int, status int) bool {
	for _, code := range codes {
		if code == status {
			return true
		}
	}
	return false
}

// Do 执行请求，对可重试状态码做指数退避重试，并返回最终状态。
func (c *Client) Do(ctx context.Context, method, path string, body any) (int, []byte, error) {
	var raw []byte
	if body != nil {
		var err error
		raw, err = json.Marshal(body)
		if err != nil {
			return 0, nil, fmt.Errorf("a11y client: encode body: %w", err)
		}
	}
	var lastErr *APIError
	for attempt := 1; attempt <= c.cfg.MaxRetries; attempt++ {
		status, payload, err := c.once(ctx, method, path, raw)
		if err == nil {
			if retryableCode(c.cfg.RetryOnCodes, status) && attempt < c.cfg.MaxRetries {
				lastErr = decodeAPIError(status, payload, attempt)
				if waitErr := c.backoff(ctx, attempt); waitErr != nil {
					return status, payload, waitErr
				}
				continue
			}
			if status >= 400 {
				return status, payload, decodeAPIError(status, payload, attempt)
			}
			return status, payload, nil
		}
		lastErr = &APIError{Status: 0, Code: "TRANSPORT_ERROR", Message: err.Error(), Retryable: true, Attempts: attempt}
		if attempt >= c.cfg.MaxRetries {
			break
		}
		if waitErr := c.backoff(ctx, attempt); waitErr != nil {
			return 0, nil, waitErr
		}
	}
	return 0, nil, lastErr
}

func (c *Client) once(ctx context.Context, method, path string, raw []byte) (int, []byte, error) {
	var reader io.Reader
	if raw != nil {
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequestWithContext(ctx, method, strings.TrimRight(c.cfg.BaseURL, "/")+path, reader)
	if err != nil {
		return 0, nil, err
	}
	if raw != nil {
		req.Header.Set("Content-Type", "application/json; charset=utf-8")
	}
	req.Header.Set("Accept", "application/json")
	resp, err := c.cfg.HTTPClient.Do(req)
	if err != nil {
		return 0, nil, err
	}
	defer resp.Body.Close()
	payload, err := io.ReadAll(resp.Body)
	if err != nil {
		return resp.StatusCode, nil, err
	}
	return resp.StatusCode, payload, nil
}

func (c *Client) backoff(ctx context.Context, attempt int) error {
	wait := time.Duration(math.Pow(2, float64(attempt-1))) * c.cfg.BaseBackoff
	if c.cfg.Sleep == nil {
		return ctx.Err()
	}
	done := make(chan struct{})
	go func() {
		c.cfg.Sleep(wait)
		close(done)
	}()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-done:
		return nil
	}
}

func decodeAPIError(status int, payload []byte, attempt int) *APIError {
	apiErr := &APIError{Status: status, Attempts: attempt, Code: "UNKNOWN", Retryable: false}
	var decoded struct {
		Error     string `json:"error"`
		Code      string `json:"code"`
		Status    string `json:"status"`
		Retryable bool   `json:"retryable"`
	}
	if json.Unmarshal(payload, &decoded) == nil && decoded.Code != "" {
		apiErr.Code = decoded.Code
		apiErr.Message = decoded.Error
		apiErr.Retryable = decoded.Retryable
		return apiErr
	}
	apiErr.Message = string(payload)
	return apiErr
}
