// Package resendx covers gaps in the Resend SDK: a request helper for missing
// endpoints, and mapping SDK errors to diagnostics.
package resendx

import (
	"context"
	"fmt"

	"github.com/resend/resend-go/v4"
)

// Client calls endpoints the SDK lacks. It reuses the SDK's HTTP client, so
// auth, base URL, user agent, rate limiting and retries apply, and errors are
// the SDK's types.
type Client struct {
	sdk *resend.Client
}

// New returns a Client that sends its requests through sdk.
func New(sdk *resend.Client) *Client {
	return &Client{sdk: sdk}
}

// Do sends a request. path is relative to the SDK's BaseURL, without a
// leading slash ("domains/abc"). A non-nil body is JSON-encoded. out receives
// the decoded response and must be nil when there is no body (204, empty 200).
func (c *Client) Do(ctx context.Context, method, path string, body, out any) error {
	req, err := c.sdk.NewRequest(ctx, method, path, body)
	if err != nil {
		return fmt.Errorf("building %s %s request: %w", method, path, err)
	}
	if _, err := c.sdk.Perform(req, out); err != nil {
		return err
	}
	return nil
}
