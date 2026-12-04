// Package transport provides an http.RoundTripper that rate limits requests to
// the Resend API and retries the ones that can safely be retried.
package transport

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"io"
	"math"
	"math/rand/v2"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"
)

const (
	backoffBase = 500 * time.Millisecond
	backoffCap  = 30 * time.Second

	// maxServerWait caps Retry-After / RateLimit-Reset. A longer ask returns
	// the 429 to the caller rather than parking the run.
	maxServerWait = 60 * time.Second

	// maxPeekBytes bounds how much of a 429 body is read for a quota error.
	maxPeekBytes = 64 << 10
)

// Options configures New. Zero values are usable: no rate limit, no retries,
// real sleeping and randomness, and no logging.
type Options struct {
	// RequestsPerSecond is the shared sustained rate; <= 0 disables limiting.
	RequestsPerSecond float64
	// MaxRetries is the number of retries after the first attempt.
	MaxRetries int
	// Sleep waits for d or until ctx ends, returning ctx's error in that case.
	Sleep func(ctx context.Context, d time.Duration) error
	// Rand returns a number in [0, 1) used for backoff jitter.
	Rand func() float64
	// Logger receives one debug message per retry, never with headers,
	// bodies or credentials.
	Logger func(ctx context.Context, msg string, fields map[string]any)
}

// QuotaError is a Resend 429 from an exhausted quota rather than the request
// rate. Waiting does not help, so RoundTrip returns it instead of retrying.
// net/http wraps it in a *url.Error; detect it with errors.As.
type QuotaError struct {
	// Kind is "daily" or "monthly".
	Kind string
}

func (e QuotaError) Error() string {
	return "Resend " + e.Kind + " sending quota exceeded"
}

type roundTripper struct {
	base       http.RoundTripper
	bucket     *bucket
	maxRetries int
	sleep      func(ctx context.Context, d time.Duration) error
	rand       func() float64
	logger     func(ctx context.Context, msg string, fields map[string]any)
}

// New wraps base with rate limiting (shared by all its requests) and retries.
func New(base http.RoundTripper, opts Options) http.RoundTripper {
	if base == nil {
		base = http.DefaultTransport
	}
	rt := &roundTripper{
		base:       base,
		maxRetries: max(opts.MaxRetries, 0),
		sleep:      opts.Sleep,
		rand:       opts.Rand,
		logger:     opts.Logger,
	}
	if rt.sleep == nil {
		rt.sleep = sleepContext
	}
	if rt.rand == nil {
		rt.rand = rand.Float64
	}
	if rt.logger == nil {
		rt.logger = func(context.Context, string, map[string]any) {}
	}
	if opts.RequestsPerSecond > 0 {
		rt.bucket = newBucket(opts.RequestsPerSecond, time.Now)
		rt.bucket.sleep = rt.sleep
	}
	return rt
}

func (t *roundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	ctx := req.Context()

	// Buffer the body once so every attempt can resend it.
	var body []byte
	if req.Body != nil && req.Body != http.NoBody {
		var err error
		body, err = io.ReadAll(req.Body)
		_ = req.Body.Close()
		if err != nil {
			return nil, err
		}
	}

	replayable := isIdempotent(req)
	for attempt := 0; ; attempt++ {
		if t.bucket != nil {
			if err := t.bucket.wait(ctx); err != nil {
				return nil, err
			}
		}

		attemptReq := req.Clone(ctx)
		if body != nil {
			attemptReq.Body = io.NopCloser(bytes.NewReader(body))
			attemptReq.GetBody = func() (io.ReadCloser, error) {
				return io.NopCloser(bytes.NewReader(body)), nil
			}
			attemptReq.ContentLength = int64(len(body))
		}

		resp, err := t.base.RoundTrip(attemptReq)

		var (
			retry  bool
			reason string
			header http.Header
		)
		switch {
		case err != nil:
			// Retry only replayable requests, not once the caller gave up,
			// and not errors that repeating cannot fix.
			retry = replayable && ctx.Err() == nil && !isPermanent(err)
			reason = "network error"
		case resp.StatusCode == http.StatusTooManyRequests:
			// A 429 was not processed, so any method may repeat, unless a
			// quota is exhausted.
			var kind string
			resp, retry, kind = peekQuota(resp)
			if kind != "" {
				_ = resp.Body.Close()
				return nil, &QuotaError{Kind: kind}
			}
			reason = "rate limited"
			header = resp.Header
		case isTransient(resp.StatusCode):
			retry = replayable
			reason = "server error"
			header = resp.Header
		}
		if !retry || attempt >= t.maxRetries {
			return resp, err
		}

		wait, ok := t.delay(header, attempt)
		if !ok {
			return resp, err
		}
		if resp != nil {
			_, _ = io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
		}
		t.logger(ctx, "retrying Resend API request", map[string]any{
			"method":  req.Method,
			"path":    req.URL.Path,
			"attempt": attempt + 1,
			"wait":    wait.String(),
			"reason":  reason,
		})
		if err := t.sleep(ctx, wait); err != nil {
			return nil, err
		}
	}
}

// delay chooses how long to wait before the next attempt: the server's
// Retry-After, else its RateLimit-Reset, else exponential backoff with jitter.
// It returns false when the server asks for more than maxServerWait.
func (t *roundTripper) delay(h http.Header, attempt int) (time.Duration, bool) {
	for _, name := range []string{"Retry-After", "RateLimit-Reset"} {
		if secs, ok := parseSeconds(h.Get(name)); ok {
			if secs > maxServerWait.Seconds() {
				return 0, false
			}
			return time.Duration(secs * float64(time.Second)), true
		}
	}
	d := float64(backoffBase) * math.Pow(2, float64(attempt)) * (0.5 + t.rand())
	return time.Duration(math.Min(d, float64(backoffCap))), true
}

// parseSeconds parses a non-negative, finite delay in seconds. HTTP-date
// Retry-After values are unsupported: Resend sends seconds.
func parseSeconds(v string) (float64, bool) {
	v = strings.TrimSpace(v)
	if v == "" {
		return 0, false
	}
	s, err := strconv.ParseFloat(v, 64)
	if err != nil || math.IsNaN(s) || math.IsInf(s, 0) || s < 0 {
		return 0, false
	}
	return s, true
}

// isPermanent reports whether a network error gives the same result every
// time, such as a host name that does not exist (a typo in base_url) or a
// certificate that fails verification, so retrying would only delay it.
func isPermanent(err error) bool {
	var dnsErr *net.DNSError
	if errors.As(err, &dnsErr) && dnsErr.IsNotFound {
		return true
	}
	var (
		verifyErr    *tls.CertificateVerificationError
		authorityErr x509.UnknownAuthorityError
		hostnameErr  x509.HostnameError
		invalidErr   x509.CertificateInvalidError
	)
	return errors.As(err, &verifyErr) || errors.As(err, &authorityErr) ||
		errors.As(err, &hostnameErr) || errors.As(err, &invalidErr)
}

// isTransient reports whether a server error is worth retrying. Other 5xx
// codes (501, 505) give the same answer every time.
func isTransient(code int) bool {
	switch code {
	case http.StatusInternalServerError, http.StatusBadGateway,
		http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return true
	}
	return false
}

// isIdempotent reports whether req can be repeated without a duplicate side
// effect: an idempotent method, or a POST with an Idempotency-Key.
func isIdempotent(req *http.Request) bool {
	switch req.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions, http.MethodPut,
		http.MethodDelete, http.MethodPatch:
		return true
	}
	return req.Header.Get("Idempotency-Key") != ""
}

// peekQuota reads a 429 body to tell quota exhaustion from rate limiting,
// restoring the body. It returns the response, whether to retry, and the
// quota kind ("daily" or "monthly") when a quota is exhausted.
func peekQuota(resp *http.Response) (*http.Response, bool, string) {
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxPeekBytes))
	if err != nil {
		// Hand the caller what was read, then the read error.
		resp.Body = &prefixedBody{Reader: io.MultiReader(bytes.NewReader(data), errReader{err}), Closer: resp.Body}
		return resp, true, ""
	}
	// Restore the body, including anything beyond the peek limit.
	resp.Body = &prefixedBody{Reader: io.MultiReader(bytes.NewReader(data), resp.Body), Closer: resp.Body}

	var parsed struct {
		Name string `json:"name"`
	}
	if json.Unmarshal(data, &parsed) == nil {
		switch parsed.Name {
		case "daily_quota_exceeded":
			return resp, false, "daily"
		case "monthly_quota_exceeded":
			return resp, false, "monthly"
		}
	}
	return resp, true, ""
}

type prefixedBody struct {
	io.Reader
	io.Closer
}

type errReader struct{ err error }

func (r errReader) Read([]byte) (int, error) { return 0, r.err }
