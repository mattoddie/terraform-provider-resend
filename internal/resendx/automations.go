package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// Automation is GET /automations/{id}, with steps and connections as raw
// JSON: the SDK's map[string]any loses exact numbers and shape.
type Automation struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at"`
	UpdatedAt   string          `json:"updated_at"`
	Steps       json.RawMessage `json:"steps"`
	Connections json.RawMessage `json:"connections"`
}

// CreateAutomationRequest is the body of POST /automations. Steps and
// Connections are JSON arrays, sent as is.
type CreateAutomationRequest struct {
	Name        string          `json:"name"`
	Status      string          `json:"status,omitempty"`
	Steps       json.RawMessage `json:"steps"`
	Connections json.RawMessage `json:"connections"`
}

// CreateAutomation creates an automation and returns its id.
func (c *Client) CreateAutomation(ctx context.Context, req CreateAutomationRequest) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.Do(ctx, http.MethodPost, "automations", req, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// GetAutomation reads an automation by id.
func (c *Client) GetAutomation(ctx context.Context, id string) (Automation, error) {
	var a Automation
	if err := c.Do(ctx, http.MethodGet, "automations/"+url.PathEscape(id), nil, &a); err != nil {
		return Automation{}, err
	}
	return a, nil
}

// UpdateAutomationRequest is the body of PATCH /automations/{id}. Empty
// fields are left out. Resend requires steps and connections together.
type UpdateAutomationRequest struct {
	Name        string          `json:"name,omitempty"`
	Status      string          `json:"status,omitempty"`
	Steps       json.RawMessage `json:"steps,omitempty"`
	Connections json.RawMessage `json:"connections,omitempty"`
}

// CancelAutomationRun cancels one run of an automation with POST
// /automations/{id}/runs/{run_id}/cancel and returns the status Resend
// reports (cancelled).
func (c *Client) CancelAutomationRun(ctx context.Context, automationID, runID string) (string, error) {
	var out struct {
		Status string `json:"status"`
	}
	path := "automations/" + url.PathEscape(automationID) + "/runs/" + url.PathEscape(runID) + "/cancel"
	if err := c.Do(ctx, http.MethodPost, path, nil, &out); err != nil {
		return "", err
	}
	return out.Status, nil
}

// UpdateAutomation updates an automation, discarding the ({"object", "id"})
// response.
func (c *Client) UpdateAutomation(ctx context.Context, id string, req UpdateAutomationRequest) error {
	return c.Do(ctx, http.MethodPatch, "automations/"+url.PathEscape(id), req, nil)
}
