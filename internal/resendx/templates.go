package resendx

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// Template is GET /templates/{id}. The SDK's lacks current_version_id and
// has_unpublished_versions and cannot tell null from empty.
type Template struct {
	ID                     string
	CurrentVersionID       string
	Name                   string
	Alias                  *string
	From                   *string
	Subject                *string
	ReplyTo                []string
	HTML                   string
	Text                   *string
	Variables              []TemplateVariable
	CreatedAt              string
	UpdatedAt              string
	Status                 string
	PublishedAt            *string
	HasUnpublishedVersions bool
}

// TemplateVariable is a template variable. FallbackValue is raw JSON (empty
// or null when unset) so numbers keep their exact digits.
type TemplateVariable struct {
	ID            string          `json:"id"`
	Key           string          `json:"key"`
	Type          string          `json:"type"`
	FallbackValue json.RawMessage `json:"fallback_value"`
	CreatedAt     string          `json:"created_at"`
	UpdatedAt     string          `json:"updated_at"`
}

// templateJSON is the wire form; reply_to is a string, a list or null.
type templateJSON struct {
	ID                     string             `json:"id"`
	CurrentVersionID       string             `json:"current_version_id"`
	Name                   string             `json:"name"`
	Alias                  *string            `json:"alias"`
	From                   *string            `json:"from"`
	Subject                *string            `json:"subject"`
	ReplyTo                json.RawMessage    `json:"reply_to"`
	HTML                   string             `json:"html"`
	Text                   *string            `json:"text"`
	Variables              []TemplateVariable `json:"variables"`
	CreatedAt              string             `json:"created_at"`
	UpdatedAt              string             `json:"updated_at"`
	Status                 string             `json:"status"`
	PublishedAt            *string            `json:"published_at"`
	HasUnpublishedVersions bool               `json:"has_unpublished_versions"`
}

// UnmarshalJSON decodes a template, normalising reply_to to a list.
func (t *Template) UnmarshalJSON(data []byte) error {
	var j templateJSON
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
	*t = Template{
		ID: j.ID, CurrentVersionID: j.CurrentVersionID, Name: j.Name, Alias: j.Alias, From: j.From, Subject: j.Subject,
		ReplyTo: replyTo, HTML: j.HTML, Text: j.Text, Variables: j.Variables, CreatedAt: j.CreatedAt,
		UpdatedAt: j.UpdatedAt, Status: j.Status, PublishedAt: j.PublishedAt, HasUnpublishedVersions: j.HasUnpublishedVersions,
	}
	return nil
}

// GetTemplate reads a template by id or alias.
func (c *Client) GetTemplate(ctx context.Context, idOrAlias string) (Template, error) {
	var t Template
	if err := c.Do(ctx, http.MethodGet, "templates/"+url.PathEscape(idOrAlias), nil, &t); err != nil {
		return Template{}, err
	}
	return t, nil
}

// UpdateTemplateRequest is the body of PATCH /templates/{id}. Unlike the SDK's
// it sends null to clear: a nil Alias, From or Subject, an empty ReplyTo or
// Variables. Name and HTML are always sent; Text only when TextSet (null if
// nil).
type UpdateTemplateRequest struct {
	Name      string
	HTML      string
	Alias     *string
	From      *string
	Subject   *string
	ReplyTo   []string
	Variables []*resend.TemplateVariable
	Text      *string
	TextSet   bool
}

// MarshalJSON encodes the request, with null for cleared fields.
func (r UpdateTemplateRequest) MarshalJSON() ([]byte, error) {
	body := map[string]any{
		"name":     r.Name,
		"html":     r.HTML,
		"alias":    r.Alias,
		"from":     r.From,
		"subject":  r.Subject,
		"reply_to": nil,
	}
	if len(r.ReplyTo) > 0 {
		body["reply_to"] = r.ReplyTo
	}
	body["variables"] = nil
	if len(r.Variables) > 0 {
		body["variables"] = r.Variables
	}
	if r.TextSet {
		body["text"] = r.Text
	}
	return json.Marshal(body)
}

// UpdateTemplate updates a template by id or alias, discarding the response.
func (c *Client) UpdateTemplate(ctx context.Context, idOrAlias string, req UpdateTemplateRequest) error {
	return c.Do(ctx, http.MethodPatch, "templates/"+url.PathEscape(idOrAlias), req, nil)
}
