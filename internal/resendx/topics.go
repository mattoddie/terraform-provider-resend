package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"strconv"

	"github.com/resend/resend-go/v4"
)

// Topic is a topic. The SDK's lacks visibility and cannot tell a null
// description from empty.
type Topic struct {
	ID                  string  `json:"id"`
	Name                string  `json:"name"`
	Description         *string `json:"description"`
	DefaultSubscription string  `json:"default_subscription"`
	Visibility          string  `json:"visibility"`
	CreatedAt           string  `json:"created_at"`
}

// CreateTopicRequest is the body of POST /topics. A nil Description or empty
// Visibility is left out for the API default.
type CreateTopicRequest struct {
	Name                string  `json:"name"`
	DefaultSubscription string  `json:"default_subscription"`
	Description         *string `json:"description,omitempty"`
	Visibility          string  `json:"visibility,omitempty"`
}

// CreateTopic creates a topic and returns its id; read it back with GetTopic.
func (c *Client) CreateTopic(ctx context.Context, req CreateTopicRequest) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.Do(ctx, http.MethodPost, "topics", req, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// GetTopic reads a topic by id.
func (c *Client) GetTopic(ctx context.Context, id string) (Topic, error) {
	var t Topic
	if err := c.Do(ctx, http.MethodGet, "topics/"+url.PathEscape(id), nil, &t); err != nil {
		return Topic{}, err
	}
	return t, nil
}

// ListTopics reads one page of topics, newest first.
func (c *Client) ListTopics(ctx context.Context, opts *resend.ListOptions) (topics []Topic, hasMore bool, err error) {
	path := "topics" + pageQuery(opts)
	var out struct {
		HasMore bool    `json:"has_more"`
		Data    []Topic `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, path, nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// UpdateTopicRequest is the body of PATCH /topics/{id}. All fields are always
// sent; a nil Description clears it. default_subscription is fixed at creation.
type UpdateTopicRequest struct {
	Name        string
	Description *string
	Visibility  string
}

// MarshalJSON encodes the request, with null for a cleared description.
func (r UpdateTopicRequest) MarshalJSON() ([]byte, error) {
	return json.Marshal(map[string]any{
		"name":        r.Name,
		"description": r.Description,
		"visibility":  r.Visibility,
	})
}

// UpdateTopic updates a topic, discarding the response.
func (c *Client) UpdateTopic(ctx context.Context, id string, req UpdateTopicRequest) error {
	return c.Do(ctx, http.MethodPatch, "topics/"+url.PathEscape(id), req, nil)
}

// pageQuery returns "?limit=..&after=.." (or "") for list pagination options.
func pageQuery(opts *resend.ListOptions) string {
	q := url.Values{}
	if opts != nil {
		if opts.Limit != nil {
			q.Set("limit", strconv.Itoa(*opts.Limit))
		}
		if opts.After != nil {
			q.Set("after", *opts.After)
		}
		if opts.Before != nil {
			q.Set("before", *opts.Before)
		}
	}
	if len(q) == 0 {
		return ""
	}
	return "?" + q.Encode()
}
