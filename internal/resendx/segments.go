package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// Segment is GET /segments/{id}; the SDK's lacks filter.
type Segment struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Filter is the raw JSON filter; empty or null when there is none.
	Filter    json.RawMessage `json:"filter"`
	CreatedAt string          `json:"created_at"`
}

// CreateSegmentRequest is the body of POST /segments. An empty Filter is left
// out; otherwise it must be the JSON of an object.
type CreateSegmentRequest struct {
	Name   string          `json:"name"`
	Filter json.RawMessage `json:"filter,omitempty"`
}

// CreateSegment creates a segment and returns its id.
func (c *Client) CreateSegment(ctx context.Context, req CreateSegmentRequest) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.Do(ctx, http.MethodPost, "segments", req, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// GetSegment reads a segment by id.
func (c *Client) GetSegment(ctx context.Context, id string) (Segment, error) {
	var s Segment
	if err := c.Do(ctx, http.MethodGet, "segments/"+url.PathEscape(id), nil, &s); err != nil {
		return Segment{}, err
	}
	return s, nil
}

// ListSegments reads one page of segments, newest first, without filters.
func (c *Client) ListSegments(ctx context.Context, opts *resend.ListOptions) (segments []Segment, hasMore bool, err error) {
	var out struct {
		HasMore bool      `json:"has_more"`
		Data    []Segment `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, "segments"+pageQuery(opts), nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// UpdateSegmentRequest is the body of PATCH /segments/{id}. Resend documents
// only name as changeable; the filter is set at creation.
type UpdateSegmentRequest struct {
	Name string `json:"name"`
}

// UpdateSegment updates a segment, discarding the response.
func (c *Client) UpdateSegment(ctx context.Context, id string, req UpdateSegmentRequest) error {
	return c.Do(ctx, http.MethodPatch, "segments/"+url.PathEscape(id), req, nil)
}

// HasFilter reports whether a raw filter is set (not empty, null or {}).
func HasFilter(raw json.RawMessage) bool {
	var v any
	if len(raw) == 0 || json.Unmarshal(raw, &v) != nil || v == nil {
		return false
	}
	if m, ok := v.(map[string]any); ok && len(m) == 0 {
		return false
	}
	return true
}
