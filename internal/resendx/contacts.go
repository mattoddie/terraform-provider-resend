package resendx

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
)

// UpdateContactRequest is the body of PATCH /contacts/{id}. Unlike the SDK's
// it sends null to clear a nil FirstName, LastName or property value, and it
// has no email: the API reference lists none for this endpoint. A nil
// Unsubscribed and empty Properties are left out.
type UpdateContactRequest struct {
	FirstName    *string
	LastName     *string
	Unsubscribed *bool
	// Properties maps property keys to a string, a float64 or nil (clear).
	Properties map[string]any
}

// MarshalJSON encodes the request, with null for cleared fields.
func (r UpdateContactRequest) MarshalJSON() ([]byte, error) {
	body := map[string]any{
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

// UpdateContact updates a contact by id, discarding the response.
func (c *Client) UpdateContact(ctx context.Context, id string, req UpdateContactRequest) error {
	return c.Do(ctx, http.MethodPatch, "contacts/"+url.PathEscape(id), req, nil)
}
