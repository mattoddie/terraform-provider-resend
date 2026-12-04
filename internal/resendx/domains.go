package resendx

import (
	"context"
	"net/http"
	"net/url"

	"github.com/resend/resend-go/v4"
)

// UpdateDomainRequest is the body of PATCH /domains/{id}. Nil fields are left
// out. Unlike the SDK's it can send false and an empty tracking_subdomain,
// and carries capabilities.
type UpdateDomainRequest struct {
	OpenTracking      *bool                      `json:"open_tracking,omitempty"`
	ClickTracking     *bool                      `json:"click_tracking,omitempty"`
	Tls               *string                    `json:"tls,omitempty"`
	TrackingSubdomain *string                    `json:"tracking_subdomain,omitempty"`
	Capabilities      *resend.DomainCapabilities `json:"capabilities,omitempty"`
}

// UpdateDomain updates a domain's settings, discarding the response; read
// the domain again for its state.
func (c *Client) UpdateDomain(ctx context.Context, id string, req UpdateDomainRequest) error {
	return c.Do(ctx, http.MethodPatch, "domains/"+url.PathEscape(id), req, nil)
}

// Domain is GET /domains/{id} or a GET /domains item: the SDK's Domain with
// open_tracking and click_tracking as pointers, nil when omitted, since plain
// bools read as false and show as drift. They shadow the embedded fields.
type Domain struct {
	resend.Domain
	OpenTracking  *bool `json:"open_tracking"`
	ClickTracking *bool `json:"click_tracking"`
}

// GetDomain reads a domain.
func (c *Client) GetDomain(ctx context.Context, id string) (Domain, error) {
	var d Domain
	err := c.Do(ctx, http.MethodGet, "domains/"+url.PathEscape(id), nil, &d)
	return d, err
}

// ListDomains reads one page of domains. Items carry no records or
// tracking_subdomain.
func (c *Client) ListDomains(ctx context.Context, opts *resend.ListOptions) (domains []Domain, hasMore bool, err error) {
	var out struct {
		Data    []Domain `json:"data"`
		HasMore bool     `json:"has_more"`
	}
	if err := c.Do(ctx, http.MethodGet, "domains"+pageQuery(opts), nil, &out); err != nil {
		return nil, false, err
	}
	return out.Data, out.HasMore, nil
}
