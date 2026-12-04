package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// GetEvent reads an event definition by id or name. Unlike the SDK, it
// escapes the identifier, which names may need.
func (c *Client) GetEvent(ctx context.Context, idOrName string) (resend.Event, error) {
	var e resend.Event
	if err := c.Do(ctx, http.MethodGet, "events/"+url.PathEscape(idOrName), nil, &e); err != nil {
		return resend.Event{}, err
	}
	return e, nil
}

// SendEvent sends an event with POST /events/send. body is the JSON request,
// sent as is; key is the Idempotency-Key (sent when not empty), with which
// the transport can retry safely. The SDK's Send takes no key. It returns the
// response, whose body is already closed, so callers can read headers such
// as Idempotent-Replayed.
func (c *Client) SendEvent(ctx context.Context, body json.RawMessage, key string) (*http.Response, error) {
	return c.postWithKey(ctx, "events/send", body, key, nil)
}

// UpdateEventRequest is the body of PATCH /events/{id}. Unlike the SDK's it
// always sends schema, so a nil Schema clears it.
type UpdateEventRequest struct {
	Schema map[string]string `json:"schema"`
}

// UpdateEvent replaces an event's schema, discarding the response.
func (c *Client) UpdateEvent(ctx context.Context, id string, req UpdateEventRequest) error {
	return c.Do(ctx, http.MethodPatch, "events/"+url.PathEscape(id), req, nil)
}
