package resendx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// SendEmail sends one email with POST /emails and returns its id. key is the
// Idempotency-Key (sent when not empty); with one, the transport can retry
// safely. The SDK re-encodes body, adding a trailing newline, so callers
// derive the default key from the canonical JSON, not the wire bytes.
func (c *Client) SendEmail(ctx context.Context, body json.RawMessage, key string) (string, error) {
	var out struct {
		ID string `json:"id"`
	}
	if err := c.doWithKey(ctx, "emails", body, key, &out); err != nil {
		return "", err
	}
	return out.ID, nil
}

// SendEmailBatch sends up to 100 emails with POST /emails/batch in strict
// (all or nothing) mode. body is the JSON array, sent as is; key covers the
// whole batch. It returns the ids in the order sent.
func (c *Client) SendEmailBatch(ctx context.Context, body json.RawMessage, key string) ([]string, error) {
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := c.doWithKey(ctx, "emails/batch", body, key, &out); err != nil {
		return nil, err
	}
	ids := make([]string, len(out.Data))
	for i, d := range out.Data {
		ids[i] = d.ID
	}
	return ids, nil
}

func (c *Client) doWithKey(ctx context.Context, path string, body json.RawMessage, key string, out any) error {
	_, err := c.postWithKey(ctx, path, body, key, out)
	return err
}

// postWithKey is doWithKey returning the response, whose headers (such as
// Idempotent-Replayed) stay readable after its body is consumed.
func (c *Client) postWithKey(ctx context.Context, path string, body json.RawMessage, key string, out any) (*http.Response, error) {
	req, err := c.sdk.NewRequestWithOptions(ctx, http.MethodPost, path, body, &resend.SendEmailOptions{IdempotencyKey: key})
	if err != nil {
		return nil, fmt.Errorf("building POST %s request: %w", path, err)
	}
	return c.sdk.Perform(req, out)
}

// Email is GET /emails/{id}. The SDK's lacks scheduled_at and tags and cannot
// tell null html or text from empty.
type Email struct {
	ID          string       `json:"id"`
	From        string       `json:"from"`
	To          []string     `json:"to"`
	Cc          []string     `json:"cc"`
	Bcc         []string     `json:"bcc"`
	ReplyTo     []string     `json:"reply_to"`
	Subject     string       `json:"subject"`
	HTML        *string      `json:"html"`
	Text        *string      `json:"text"`
	LastEvent   string       `json:"last_event"`
	CreatedAt   string       `json:"created_at"`
	ScheduledAt *string      `json:"scheduled_at"`
	Tags        []resend.Tag `json:"tags"`
	MessageID   *string      `json:"message_id"`
}

// GetEmail reads a sent email by id.
func (c *Client) GetEmail(ctx context.Context, id string) (Email, error) {
	var e Email
	if err := c.Do(ctx, http.MethodGet, "emails/"+url.PathEscape(id), nil, &e); err != nil {
		return Email{}, err
	}
	return e, nil
}

// AttachmentMeta describes an email attachment, without its content or
// signed download URL.
type AttachmentMeta struct {
	ID                 string  `json:"id"`
	Filename           *string `json:"filename"`
	ContentType        *string `json:"content_type"`
	ContentDisposition *string `json:"content_disposition"`
	ContentID          *string `json:"content_id"`
}

// ListEmailAttachments reads one page of a sent email's attachments.
func (c *Client) ListEmailAttachments(ctx context.Context, id string, opts *resend.ListOptions) ([]AttachmentMeta, bool, error) {
	var out struct {
		HasMore bool             `json:"has_more"`
		Data    []AttachmentMeta `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, "emails/"+url.PathEscape(id)+"/attachments"+pageQuery(opts), nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// ReceivedEmailAuthentication is a received email's SPF, DKIM and DMARC
// results: pass, fail, gray, processing_failed or unknown.
type ReceivedEmailAuthentication struct {
	SPF   *string `json:"spf"`
	DKIM  *string `json:"dkim"`
	DMARC *string `json:"dmarc"`
}

// ReceivedEmail is GET /emails/receiving/{id}, without the raw message's
// signed download URL. The SDK's lacks authentication and cannot tell null
// html or text from empty.
type ReceivedEmail struct {
	ID          string                     `json:"id"`
	From        string                     `json:"from"`
	To          []string                   `json:"to"`
	Cc          []string                   `json:"cc"`
	Bcc         []string                   `json:"bcc"`
	ReplyTo     []string                   `json:"reply_to"`
	ReceivedFor []string                   `json:"received_for"`
	Subject     string                     `json:"subject"`
	HTML        *string                    `json:"html"`
	Text        *string                    `json:"text"`
	Headers     map[string]json.RawMessage `json:"headers"`
	MessageID   *string                    `json:"message_id"`
	CreatedAt   string                     `json:"created_at"`
	Attachments []AttachmentMeta           `json:"attachments"`
	// Authentication is null for emails received before Resend added it.
	Authentication *ReceivedEmailAuthentication `json:"authentication"`
}

// GetReceivedEmail reads a received email by id.
func (c *Client) GetReceivedEmail(ctx context.Context, id string) (ReceivedEmail, error) {
	var e ReceivedEmail
	if err := c.Do(ctx, http.MethodGet, "emails/receiving/"+url.PathEscape(id), nil, &e); err != nil {
		return ReceivedEmail{}, err
	}
	return e, nil
}
