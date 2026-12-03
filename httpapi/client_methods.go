package httpapi

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// ExhibitInput is the client-side exhibit representation.
type ExhibitInput struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Category   string   `json:"category"`
	Transports []string `json:"transports"`
}

// CreateApplication opens a new loan application.
func (c *Client) CreateApplication(ctx context.Context, id string, exhibits []ExhibitInput) (json.RawMessage, error) {
	body := map[string]any{"id": id, "exhibits": exhibits}
	_, payload, err := c.do(ctx, http.MethodPost, "/applications", body, nil)
	return payload, err
}

// GetPayload fetches the structured payload for an exact application version.
func (c *Client) GetPayload(ctx context.Context, id string, version int) (json.RawMessage, error) {
	path := fmt.Sprintf("/applications/%s/versions/%d", url.PathEscape(id), version)
	_, payload, err := c.do(ctx, http.MethodGet, path, nil, nil)
	return payload, err
}

// AddExhibit adds one exhibit using the expected base version.
func (c *Client) AddExhibit(ctx context.Context, id string, baseVersion int, exhibit ExhibitInput) (json.RawMessage, error) {
	_, payload, err := c.do(ctx, http.MethodPost,
		fmt.Sprintf("/applications/%s/exhibits", url.PathEscape(id)), exhibit, versionHeader(baseVersion))
	return payload, err
}

// RemoveExhibit removes one exhibit using the expected base version.
func (c *Client) RemoveExhibit(ctx context.Context, id string, baseVersion int, exhibitID string) (json.RawMessage, error) {
	path := fmt.Sprintf("/applications/%s/exhibits/%s", url.PathEscape(id), url.PathEscape(exhibitID))
	_, payload, err := c.do(ctx, http.MethodDelete, path, nil, versionHeader(baseVersion))
	return payload, err
}

// StageTransport stages a new transport mode without committing it.
func (c *Client) StageTransport(ctx context.Context, id string, baseVersion int, exhibitID, mode string) (json.RawMessage, error) {
	body := map[string]string{"exhibitId": exhibitID, "mode": mode}
	_, payload, err := c.do(ctx, http.MethodPost,
		fmt.Sprintf("/applications/%s/draft/transports", url.PathEscape(id)), body, versionHeader(baseVersion))
	return payload, err
}

// CommitDraft commits the staged draft; idempotencyKey enables safe retries.
func (c *Client) CommitDraft(ctx context.Context, id, idempotencyKey string) (json.RawMessage, error) {
	headers := map[string]string{}
	if idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	_, payload, err := c.do(ctx, http.MethodPost,
		fmt.Sprintf("/applications/%s/draft/commit", url.PathEscape(id)), nil, headers)
	return payload, err
}

// CancelDraft discards the staged draft.
func (c *Client) CancelDraft(ctx context.Context, id string) error {
	_, _, err := c.do(ctx, http.MethodDelete,
		fmt.Sprintf("/applications/%s/draft", url.PathEscape(id)), nil, nil)
	return err
}

// Submit runs the submission pipeline. A response with Blocked=true means
// the operation was parked in the recovery queue for later recovery.
func (c *Client) Submit(ctx context.Context, id string, baseVersion int, idempotencyKey string) (*SubmitResponse, error) {
	headers := versionHeader(baseVersion)
	if idempotencyKey != "" {
		headers["Idempotency-Key"] = idempotencyKey
	}
	_, payload, err := c.do(ctx, http.MethodPost,
		fmt.Sprintf("/applications/%s/submit", url.PathEscape(id)), nil, headers)
	if err != nil {
		return nil, err
	}
	var resp SubmitResponse
	if err := json.Unmarshal(payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}

// RecoverTask retries a parked operation by its task id.
func (c *Client) RecoverTask(ctx context.Context, taskID string) (*SubmitResponse, error) {
	path := fmt.Sprintf("/recovery/%s/recover", url.PathEscape(taskID))
	_, payload, err := c.do(ctx, http.MethodPost, path, nil, nil)
	if err != nil {
		return nil, err
	}
	var resp SubmitResponse
	if err := json.Unmarshal(payload, &resp); err != nil {
		return nil, err
	}
	return &resp, nil
}
