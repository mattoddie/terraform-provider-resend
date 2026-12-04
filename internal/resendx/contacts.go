package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// UpdateContactRequest is the body of PATCH /contacts/{id}. Unlike the SDK's
// it sends null to clear a nil FirstName, LastName or property value. Email
// is always sent; a nil Unsubscribed and empty Properties are left out.
type UpdateContactRequest struct {
	Email        string
	FirstName    *string
	LastName     *string
	Unsubscribed *bool
	// Properties maps property keys to a string, a float64 or nil (clear).
	Properties map[string]any
}

// MarshalJSON encodes the request, with null for cleared fields.
func (r UpdateContactRequest) MarshalJSON() ([]byte, error) {
	body := map[string]any{
		"email":      r.Email,
		"first_name": r.FirstName,
		"last_name":  r.LastName,
	}
	if r.Unsubscribed != nil {
		body["unsubscribed"] = *r.Unsubscribed
	}
	if len(r.Properties) > 0 {
		body["properties"] = r.Properties
	}
	return json.Marshal(body)
}

// ContactImport is an item of GET /contacts/imports; the SDK's lacks
// completed_at.
type ContactImport struct {
	ID          string                      `json:"id"`
	Status      string                      `json:"status"`
	CreatedAt   string                      `json:"created_at"`
	CompletedAt *string                     `json:"completed_at"`
	Counts      *resend.ContactImportCounts `json:"counts"`
}

// ListContactImports reads one page of contact imports, newest first, of one
// status when status is not empty.
func (c *Client) ListContactImports(ctx context.Context, status string, opts *resend.ListOptions) ([]ContactImport, bool, error) {
	q := pageQuery(opts)
	if status != "" {
		sep := "?"
		if q != "" {
			sep = "&"
		}
		q += sep + "status=" + url.QueryEscape(status)
	}
	var out struct {
		HasMore bool            `json:"has_more"`
		Data    []ContactImport `json:"data"`
	}
	if err := c.Do(ctx, http.MethodGet, "contacts/imports"+q, nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}

// UpdateContact updates a contact by id, discarding the response.
func (c *Client) UpdateContact(ctx context.Context, id string, req UpdateContactRequest) error {
	return c.Do(ctx, http.MethodPatch, "contacts/"+url.PathEscape(id), req, nil)
}
