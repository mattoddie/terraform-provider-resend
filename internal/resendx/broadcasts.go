package resendx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// Broadcast is GET /broadcasts/{id}. The SDK's type cannot tell null from
// empty and fails on a string reply_to. List items carry only the fields up
// to SentAt.
type Broadcast struct {
	ID          string
	Name        *string
	SegmentID   string
	From        string
	Subject     string
	Status      string
	CreatedAt   string
	ScheduledAt *string
	SentAt      *string

	ReplyTo     []string
	PreviewText *string
	HTML        *string
	Text        *string
	TopicID     *string
}

// broadcastJSON is the wire form; reply_to is a string, a list or null.
type broadcastJSON struct {
	ID          string          `json:"id"`
	Name        *string         `json:"name"`
	SegmentID   string          `json:"segment_id"`
	From        string          `json:"from"`
	Subject     string          `json:"subject"`
	Status      string          `json:"status"`
	CreatedAt   string          `json:"created_at"`
	ScheduledAt *string         `json:"scheduled_at"`
	SentAt      *string         `json:"sent_at"`
	ReplyTo     json.RawMessage `json:"reply_to"`
	PreviewText *string         `json:"preview_text"`
	HTML        *string         `json:"html"`
	Text        *string         `json:"text"`
	TopicID     *string         `json:"topic_id"`
}

// UnmarshalJSON decodes a broadcast, normalising reply_to to a list.
func (b *Broadcast) UnmarshalJSON(data []byte) error {
	var j broadcastJSON
	if err := json.Unmarshal(data, &j); err != nil {
		return err
	}
	var replyTo []string
	if len(j.ReplyTo) > 0 && string(j.ReplyTo) != "null" {
		var one string
		if json.Unmarshal(j.ReplyTo, &one) == nil {
			replyTo = []string{one}
		} else if err := json.Unmarshal(j.ReplyTo, &replyTo); err != nil {
			return fmt.Errorf("decoding reply_to: %w", err)
		}
	}
	*b = Broadcast{
		ID: j.ID, Name: j.Name, SegmentID: j.SegmentID, From: j.From, Subject: j.Subject, Status: j.Status,
		CreatedAt: j.CreatedAt, ScheduledAt: j.ScheduledAt, SentAt: j.SentAt, ReplyTo: replyTo,
		PreviewText: j.PreviewText, HTML: j.HTML, Text: j.Text, TopicID: j.TopicID,
	}
	return nil
}

// GetBroadcast reads a broadcast by id.
func (c *Client) GetBroadcast(ctx context.Context, id string) (Broadcast, error) {
	var b Broadcast
	if err := c.Do(ctx, http.MethodGet, "broadcasts/"+url.PathEscape(id), nil, &b); err != nil {
		return Broadcast{}, err
	}
	return b, nil
}

// ListBroadcasts reads one page of broadcasts, newest first, without content
// (reply_to, preview_text, html, text, topic_id).
func (c *Client) ListBroadcasts(ctx context.Context, opts *resend.ListOptions) (broadcasts []Broadcast, hasMore bool, err error) {
	var out struct {
		HasMore bool        `json:"has_more"`
		Data    []Broadcast `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, "broadcasts"+pageQuery(opts), nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// UpdateBroadcastRequest is the body of PATCH /broadcasts/{id}. Unlike the
// SDK's it sends null to clear: a nil Name, PreviewText, HTML or TopicID, an
// empty ReplyTo. SegmentID, From and Subject are always sent; Text only when
// TextSet (null if nil).
type UpdateBroadcastRequest struct {
	SegmentID   string
	From        string
	Subject     string
	Name        *string
	ReplyTo     []string
	PreviewText *string
	HTML        *string
	Text        *string
	TextSet     bool
	TopicID     *string
}

// MarshalJSON encodes the request, with null for cleared fields.
func (r UpdateBroadcastRequest) MarshalJSON() ([]byte, error) {
	body := map[string]any{
		"segment_id":   r.SegmentID,
		"from":         r.From,
		"subject":      r.Subject,
		"name":         r.Name,
		"reply_to":     nil,
		"preview_text": r.PreviewText,
		"html":         r.HTML,
		"topic_id":     r.TopicID,
	}
	if len(r.ReplyTo) > 0 {
		body["reply_to"] = r.ReplyTo
	}
	if r.TextSet {
		body["text"] = r.Text
	}
	return json.Marshal(body)
}

// UpdateBroadcast updates a draft broadcast, discarding the ({"id"}) response.
func (c *Client) UpdateBroadcast(ctx context.Context, id string, req UpdateBroadcastRequest) error {
	return c.Do(ctx, http.MethodPatch, "broadcasts/"+url.PathEscape(id), req, nil)
}

// SendBroadcast sends a draft broadcast, or schedules it for a non-empty
// scheduledAt (ISO 8601 or "in 1 hour"). Unlike the SDK, an empty
// scheduled_at is left out.
func (c *Client) SendBroadcast(ctx context.Context, id, scheduledAt string) error {
	body := map[string]any{}
	if scheduledAt != "" {
		body["scheduled_at"] = scheduledAt
	}
	return c.Do(ctx, http.MethodPost, "broadcasts/"+url.PathEscape(id)+"/send", body, nil)
}
