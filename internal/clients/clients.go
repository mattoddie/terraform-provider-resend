// Package clients holds the API clients shared by every provider component.
package clients

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/transport"
)

// DefaultBaseURL is the Resend API's base URL.
const DefaultBaseURL = "https://api.resend.com/"

// ParseBaseURL checks raw is an absolute URL and adds a trailing slash, which
// the SDK needs to resolve paths. The error is worded to follow the setting
// name, as in "base_url " + err.Error().
func ParseBaseURL(raw string) (*url.URL, error) {
	base := raw
	if !strings.HasSuffix(base, "/") {
		base += "/"
	}
	u, err := url.Parse(base)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return nil, fmt.Errorf("must be an absolute URL such as %q, got %q", DefaultBaseURL, raw)
	}
	return u, nil
}

// ResponseHeaderTimeout bounds the wait for a response's headers after the
// request is sent, so a server or proxy that accepts the connection but never
// answers cannot hang a run. Resend answers in well under a second; the
// timeout is a network error, retried only when the request is replayable.
const ResponseHeaderTimeout = 60 * time.Second

// tlsHandshakeTimeout bounds the TLS handshake, as http.DefaultTransport does.
const tlsHandshakeTimeout = 10 * time.Second

// baseTransport returns a copy of http.DefaultTransport (proxy settings, dial
// timeout, connection reuse) with timeouts for a stalled handshake or a
// server that never responds.
func baseTransport() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.TLSHandshakeTimeout = tlsHandshakeTimeout
	t.ResponseHeaderTimeout = ResponseHeaderTimeout
	return t
}

// refuseRedirect stops every redirect. The Resend API never redirects, and
// Go's default policy would resend the API key's Authorization header to the
// same hostname over plain http or on another port, and to subdomains.
func refuseRedirect(req *http.Request, _ []*http.Request) error {
	return fmt.Errorf("the API answered with a redirect to %s, which the provider does not follow; check base_url", req.URL.Redacted())
}

// IsPlaintextRemote reports whether u sends requests, and so the API key,
// unencrypted to a host other than this machine.
func IsPlaintextRemote(u *url.URL) bool {
	if u.Scheme != "http" {
		return false
	}
	host := u.Hostname()
	if host == "localhost" {
		return false
	}
	ip := net.ParseIP(host)
	return ip == nil || !ip.IsLoopback()
}

// Config holds the resolved settings New builds clients from.
// MaxRetriesLimit is the largest max_retries the provider accepts.
const MaxRetriesLimit = 100

type Config struct {
	APIKey string
	// BaseURL is the absolute API base URL; a trailing slash is added.
	BaseURL           string
	RequestsPerSecond float64
	MaxRetries        int64
	UserAgent         string
	// Logger receives one debug message per retry; nil discards them.
	Logger func(ctx context.Context, msg string, fields map[string]any)
}

// New builds the SDK client on a rate-limiting, retrying transport, and X on
// top of it. The provider and test sweepers both use it, so they behave alike.
func New(cfg Config) (*Clients, error) {
	if cfg.APIKey == "" {
		return nil, fmt.Errorf("API key is empty")
	}
	u, err := ParseBaseURL(cfg.BaseURL)
	if err != nil {
		return nil, fmt.Errorf("base URL %w", err)
	}

	if cfg.MaxRetries < 0 || cfg.MaxRetries > MaxRetriesLimit {
		return nil, fmt.Errorf("max retries must be between 0 and %d, got %d", MaxRetriesLimit, cfg.MaxRetries)
	}

	// No http.Client Timeout: rate limiting and retries can exceed any fixed
	// limit. Each attempt is bounded by baseTransport's timeouts instead, and
	// request contexts carry cancellation and deadlines.
	httpClient := &http.Client{
		Transport: transport.New(baseTransport(), transport.Options{
			RequestsPerSecond: cfg.RequestsPerSecond,
			MaxRetries:        int(cfg.MaxRetries),
			Logger:            cfg.Logger,
		}),
		CheckRedirect: refuseRedirect,
	}
	sdk := resend.NewCustomClient(httpClient, cfg.APIKey)
	sdk.BaseURL = u
	sdk.UserAgent = cfg.UserAgent
	return &Clients{
		SDK:               sdk,
		X:                 resendx.New(sdk),
		RequestsPerSecond: cfg.RequestsPerSecond,
		MaxRetries:        cfg.MaxRetries,
	}, nil
}

// Clients bundles the API clients built by the provider's Configure.
type Clients struct {
	// SDK is the official Resend Go client.
	SDK *resend.Client

	// RequestsPerSecond and MaxRetries are the transport's resolved settings.
	RequestsPerSecond float64
	MaxRetries        int64

	// X covers API endpoints the SDK has no method for.
	X *resendx.Client
}

// FromResource extracts Clients from the ProviderData passed to Configure. It
// returns nil for nil data (Configure before the provider is configured), and
// nil plus an error in diags for any other type.
func FromResource(data any, diags *diag.Diagnostics) *Clients {
	if data == nil {
		return nil
	}
	c, ok := data.(*Clients)
	if !ok {
		diags.AddError(
			"Unexpected provider data type",
			fmt.Sprintf("Expected *clients.Clients, got %T. This is a bug in the provider; please report it.", data),
		)
		return nil
	}
	return c
}
