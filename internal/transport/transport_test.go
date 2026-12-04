package transport

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"errors"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// recorder is an injectable Sleep that records durations without sleeping.
type recorder struct {
	mu     sync.Mutex
	sleeps []time.Duration
}

func (r *recorder) sleep(ctx context.Context, d time.Duration) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	r.sleeps = append(r.sleeps, d)
	return nil
}

func newClient(rec *recorder, opts Options) *http.Client {
	opts.Sleep = rec.sleep
	if opts.Rand == nil {
		opts.Rand = func() float64 { return 0.5 }
	}
	return &http.Client{Transport: New(http.DefaultTransport, opts)}
}

// scripted serves the given responses in order, then repeats the last one,
// and records every request body.
type scripted struct {
	mu     sync.Mutex
	steps  []func(w http.ResponseWriter)
	bodies []string
	hits   int
}

func (s *scripted) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	b, _ := io.ReadAll(r.Body)
	s.mu.Lock()
	i := s.hits
	s.hits++
	s.bodies = append(s.bodies, string(b))
	s.mu.Unlock()
	if i >= len(s.steps) {
		i = len(s.steps) - 1
	}
	s.steps[i](w)
}

func status(code int, headers ...string) func(http.ResponseWriter) {
	return func(w http.ResponseWriter) {
		for i := 0; i+1 < len(headers); i += 2 {
			w.Header().Set(headers[i], headers[i+1])
		}
		w.WriteHeader(code)
	}
}

func ok() func(http.ResponseWriter) { return status(http.StatusOK) }

func serve(t *testing.T, steps ...func(http.ResponseWriter)) (*scripted, *httptest.Server) {
	t.Helper()
	s := &scripted{steps: steps}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	return s, srv
}

func do(t *testing.T, c *http.Client, method, url, body string, hdr ...string) *http.Response {
	t.Helper()
	var rd io.Reader
	if body != "" {
		rd = strings.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i+1 < len(hdr); i += 2 {
		req.Header.Set(hdr[i], hdr[i+1])
	}
	resp, err := c.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func TestBucket_Throttles(t *testing.T) {
	clock := time.Unix(0, 0)
	b := newBucket(2, func() time.Time { return clock })
	var waits []time.Duration
	b.sleep = func(_ context.Context, d time.Duration) error {
		waits = append(waits, d)
		clock = clock.Add(d)
		return nil
	}
	for range 5 {
		if err := b.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
	}
	var total time.Duration
	for _, d := range waits {
		total += d
	}
	if total < 1500*time.Millisecond {
		t.Errorf("total wait = %v (%v), want >= 1.5s", total, waits)
	}
}

// admittedWithin counts how many of n back-to-back waits on b finish before
// window has passed on the fake clock, advancing it by idle first.
func admittedWithin(t *testing.T, rate float64, idle, window time.Duration, n int) int {
	t.Helper()
	clock := time.Unix(0, 0)
	b := newBucket(rate, func() time.Time { return clock })
	b.sleep = func(_ context.Context, d time.Duration) error {
		clock = clock.Add(d)
		return nil
	}
	if idle > 0 {
		if err := b.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(idle)
	}
	start := clock
	admitted := 0
	for range n {
		if err := b.wait(context.Background()); err != nil {
			t.Fatal(err)
		}
		if clock.Sub(start) < window {
			admitted++
		}
	}
	return admitted
}

// TestBucket_NoBurstOverRate checks that no one-second window, at start or
// after an idle spell, admits more than the configured rate.
func TestBucket_NoBurstOverRate(t *testing.T) {
	for _, tc := range []struct {
		name string
		rate float64
		idle time.Duration
		want int
	}{
		{name: "10/s at start", rate: 10, want: 10},
		{name: "10/s after idle", rate: 10, idle: time.Minute, want: 10},
		{name: "2.5/s at start", rate: 2.5, want: 3}, // at 0, 0.4s and 0.8s
		{name: "0.5/s at start", rate: 0.5, want: 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := admittedWithin(t, tc.rate, tc.idle, time.Second, 30); got != tc.want {
				t.Errorf("admitted %d requests in the first second, want %d", got, tc.want)
			}
		})
	}
}

func TestRetry429_UsesRetryAfter(t *testing.T) {
	s, srv := serve(t, status(429, "retry-after", "3"), ok())
	rec := &recorder{}
	resp := do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
	if resp.StatusCode != 200 || s.hits != 2 {
		t.Errorf("status %d after %d requests", resp.StatusCode, s.hits)
	}
	if len(rec.sleeps) != 1 || rec.sleeps[0] != 3*time.Second {
		t.Errorf("sleeps = %v, want [3s]", rec.sleeps)
	}
}

func TestRetry429_FallsBackToRatelimitReset(t *testing.T) {
	_, srv := serve(t, status(429, "ratelimit-reset", "2"), ok())
	rec := &recorder{}
	do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
	if len(rec.sleeps) != 1 || rec.sleeps[0] != 2*time.Second {
		t.Errorf("sleeps = %v, want [2s]", rec.sleeps)
	}
}

func TestRetry429_BackoffWithJitter(t *testing.T) {
	_, srv := serve(t, status(429), status(429), status(429), ok())
	rec := &recorder{}
	do(t, newClient(rec, Options{MaxRetries: 5, Rand: func() float64 { return 0.5 }}), "GET", srv.URL, "")
	want := []time.Duration{500 * time.Millisecond, time.Second, 2 * time.Second}
	if len(rec.sleeps) != len(want) {
		t.Fatalf("sleeps = %v, want %v", rec.sleeps, want)
	}
	for i := range want {
		if rec.sleeps[i] != want[i] {
			t.Errorf("sleeps = %v, want %v", rec.sleeps, want)
		}
	}
}

func TestRetry_BackoffCapped(t *testing.T) {
	rt := New(http.DefaultTransport, Options{Rand: func() float64 { return 0.99 }}).(*roundTripper)
	if d, ok := rt.delay(nil, 20); !ok || d != 30*time.Second {
		t.Errorf("delay = %v, want 30s", d)
	}
}

func TestRetry429_GivesUpAfterMaxRetries(t *testing.T) {
	s, srv := serve(t, status(429))
	rec := &recorder{}
	resp := do(t, newClient(rec, Options{MaxRetries: 2}), "GET", srv.URL, "")
	if resp.StatusCode != 429 || s.hits != 3 {
		t.Errorf("status %d after %d requests, want 429 after 3", resp.StatusCode, s.hits)
	}
}

func TestQuota429_NotRetried(t *testing.T) {
	for name, kind := range map[string]string{"daily_quota_exceeded": "daily", "monthly_quota_exceeded": "monthly"} {
		t.Run(name, func(t *testing.T) {
			payload := `{"statusCode":429,"name":"` + name + `","message":"quota"}`
			s, srv := serve(t, func(w http.ResponseWriter) {
				w.WriteHeader(429)
				_, _ = w.Write([]byte(payload))
			})
			rec := &recorder{}
			req, _ := http.NewRequest("GET", srv.URL, nil)
			resp, err := newClient(rec, Options{MaxRetries: 3}).Do(req)
			if resp != nil {
				_ = resp.Body.Close()
			}
			var qe *QuotaError
			if !errors.As(err, &qe) || qe.Kind != kind {
				t.Fatalf("err = %v, want *QuotaError{%s}", err, kind)
			}
			if s.hits != 1 || len(rec.sleeps) != 0 {
				t.Errorf("%d requests, sleeps %v", s.hits, rec.sleeps)
			}
		})
	}
}

func TestRetry429_RateLimitBodyIsRetried(t *testing.T) {
	s, srv := serve(t, func(w http.ResponseWriter) {
		w.WriteHeader(429)
		_, _ = w.Write([]byte(`{"statusCode":429,"name":"rate_limit_exceeded","message":"slow down"}`))
	}, ok())
	rec := &recorder{}
	resp := do(t, newClient(rec, Options{MaxRetries: 3}), "POST", srv.URL, "x")
	if resp.StatusCode != 200 || s.hits != 2 {
		t.Errorf("status %d after %d requests", resp.StatusCode, s.hits)
	}
	if s.bodies[0] != "x" || s.bodies[1] != "x" {
		t.Errorf("bodies = %q", s.bodies)
	}
}

func testRetry5xx(t *testing.T, method string, hdr []string, wantHits int) {
	t.Helper()
	s, srv := serve(t, status(502), ok())
	rec := &recorder{}
	resp := do(t, newClient(rec, Options{MaxRetries: 3}), method, srv.URL, `{"a":1}`, hdr...)
	if s.hits != wantHits {
		t.Errorf("requests = %d, want %d", s.hits, wantHits)
	}
	wantStatus := 200
	if wantHits == 1 {
		wantStatus = 502
	}
	if resp.StatusCode != wantStatus {
		t.Errorf("status = %d, want %d", resp.StatusCode, wantStatus)
	}
	for i, b := range s.bodies {
		if b != `{"a":1}` {
			t.Errorf("request %d body = %q, want it replayed identically", i, b)
		}
	}
}

func TestRetry5xx_GetRetried(t *testing.T)    { testRetry5xx(t, "GET", nil, 2) }
func TestRetry5xx_DeleteRetried(t *testing.T) { testRetry5xx(t, "DELETE", nil, 2) }
func TestRetry5xx_PatchRetried(t *testing.T)  { testRetry5xx(t, "PATCH", nil, 2) }
func TestRetry5xx_PostWithoutIdempotencyKeyNotRetried(t *testing.T) {
	testRetry5xx(t, "POST", nil, 1)
}
func TestRetry5xx_PostWithIdempotencyKeyRetried(t *testing.T) {
	testRetry5xx(t, "POST", []string{"Idempotency-Key", "k1"}, 2)
}

// Only the transient server errors are retried: 501 Not Implemented, 505 HTTP
// Version Not Supported and other 5xx codes will answer the same way again.
func TestRetry5xx_OnlyTransientStatusesRetried(t *testing.T) {
	cases := map[int]int{500: 2, 502: 2, 503: 2, 504: 2, 501: 1, 505: 1, 507: 1, 599: 1}
	for code, wantHits := range cases {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			s, srv := serve(t, status(code), ok())
			rec := &recorder{}
			resp := do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
			if s.hits != wantHits {
				t.Errorf("%d: requests = %d, want %d", code, s.hits, wantHits)
			}
			if wantHits == 1 && resp.StatusCode != code {
				t.Errorf("status = %d, want %d", resp.StatusCode, code)
			}
		})
	}
}

func TestRetry429_RetryAfterAboveCeilingReturns429(t *testing.T) {
	for _, v := range []string{"3600", "61", "1e300", "99999999999999999999"} {
		t.Run(v, func(t *testing.T) {
			s, srv := serve(t, status(429, "retry-after", v), ok())
			rec := &recorder{}
			resp := do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
			if resp.StatusCode != 429 || s.hits != 1 || len(rec.sleeps) != 0 {
				t.Errorf("status %d, %d requests, sleeps %v", resp.StatusCode, s.hits, rec.sleeps)
			}
		})
	}
}

func TestRetry429_InvalidRetryAfterFallsBackToBackoff(t *testing.T) {
	for _, v := range []string{"-5", "NaN", "Inf", "soon"} {
		t.Run(v, func(t *testing.T) {
			_, srv := serve(t, status(429, "retry-after", v), ok())
			rec := &recorder{}
			do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
			if len(rec.sleeps) != 1 || rec.sleeps[0] != 500*time.Millisecond {
				t.Errorf("sleeps = %v, want [500ms]", rec.sleeps)
			}
		})
	}
}

func TestRetry429_RetryAfterAtCeilingWaits(t *testing.T) {
	_, srv := serve(t, status(429, "retry-after", "60"), ok())
	rec := &recorder{}
	do(t, newClient(rec, Options{MaxRetries: 3}), "GET", srv.URL, "")
	if len(rec.sleeps) != 1 || rec.sleeps[0] != 60*time.Second {
		t.Errorf("sleeps = %v, want [60s]", rec.sleeps)
	}
}

// failFirst fails the first round trip with a network error.
type failFirst struct {
	base  http.RoundTripper
	calls atomic.Int32
}

func (f *failFirst) RoundTrip(r *http.Request) (*http.Response, error) {
	if f.calls.Add(1) == 1 {
		return nil, &net.OpError{Op: "dial", Net: "tcp", Err: errors.New("connection refused")}
	}
	return f.base.RoundTrip(r)
}

func TestNetworkError_GetRetried(t *testing.T) {
	s, srv := serve(t, ok())
	rec := &recorder{}
	base := &failFirst{base: http.DefaultTransport}
	c := &http.Client{Transport: New(base, Options{MaxRetries: 2, Sleep: rec.sleep})}
	resp := do(t, c, "GET", srv.URL, "")
	if resp.StatusCode != 200 || s.hits != 1 || base.calls.Load() != 2 || len(rec.sleeps) != 1 {
		t.Errorf("status %d, server hits %d, attempts %d, sleeps %v", resp.StatusCode, s.hits, base.calls.Load(), rec.sleeps)
	}
}

func TestNetworkError_PostNotRetried(t *testing.T) {
	_, srv := serve(t, ok())
	base := &failFirst{base: http.DefaultTransport}
	c := &http.Client{Transport: New(base, Options{MaxRetries: 2, Sleep: (&recorder{}).sleep})}
	req, _ := http.NewRequest("POST", srv.URL, strings.NewReader("x"))
	if _, err := c.Do(req); err == nil {
		t.Error("expected the network error for a POST without an idempotency key")
	}
	if base.calls.Load() != 1 {
		t.Errorf("attempts = %d, want 1", base.calls.Load())
	}
}

// failWith fails every round trip with err.
type failWith struct {
	err   error
	calls atomic.Int32
}

func (f *failWith) RoundTrip(*http.Request) (*http.Response, error) {
	f.calls.Add(1)
	return nil, f.err
}

// TestNetworkError_PermanentNotRetried checks that errors repeating cannot
// fix fail at once, while a temporary DNS failure is still retried.
func TestNetworkError_PermanentNotRetried(t *testing.T) {
	for _, tc := range []struct {
		name     string
		err      error
		attempts int32
	}{
		{"no such host", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "no such host", Name: "api.resnd.com", IsNotFound: true}}, 1},
		{"untrusted certificate", &tls.CertificateVerificationError{Err: x509.UnknownAuthorityError{}}, 1},
		{"wrong host certificate", x509.HostnameError{Host: "api.resend.com"}, 1},
		{"expired certificate", x509.CertificateInvalidError{Reason: x509.Expired}, 1},
		{"DNS timeout", &net.OpError{Op: "dial", Net: "tcp", Err: &net.DNSError{Err: "i/o timeout", IsTimeout: true}}, 3},
	} {
		t.Run(tc.name, func(t *testing.T) {
			base := &failWith{err: tc.err}
			c := &http.Client{Transport: New(base, Options{MaxRetries: 2, Sleep: (&recorder{}).sleep})}
			req, _ := http.NewRequest("GET", "https://api.resend.com/domains", nil)
			resp, err := c.Do(req)
			if err == nil {
				_ = resp.Body.Close()
				t.Fatal("expected the network error")
			}
			if got := base.calls.Load(); got != tc.attempts {
				t.Errorf("attempts = %d, want %d", got, tc.attempts)
			}
		})
	}
}

// TestNetworkError_UntrustedTLSServerNotRetried checks a real certificate
// verification failure is recognised as permanent.
func TestNetworkError_UntrustedTLSServerNotRetried(t *testing.T) {
	s := &scripted{steps: []func(http.ResponseWriter){ok()}}
	srv := httptest.NewTLSServer(s)
	t.Cleanup(srv.Close)
	rec := &recorder{}
	// http.DefaultTransport does not trust the test server's certificate.
	c := newClient(rec, Options{MaxRetries: 2})
	req, _ := http.NewRequest("GET", srv.URL, nil)
	resp, err := c.Do(req)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("expected a certificate error")
	}
	if len(rec.sleeps) != 0 {
		t.Errorf("retried a certificate error: sleeps = %v", rec.sleeps)
	}
}

func TestContextCancelStopsWaiting(t *testing.T) {
	s, srv := serve(t, status(429, "retry-after", "10"))
	ctx, cancel := context.WithCancel(context.Background())
	c := &http.Client{Transport: New(http.DefaultTransport, Options{
		MaxRetries: 3,
		Sleep: func(ctx context.Context, _ time.Duration) error {
			cancel()
			return ctx.Err()
		},
	})}
	req, _ := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
	_, err := c.Do(req)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if s.hits != 1 {
		t.Errorf("requests = %d, want 1", s.hits)
	}
}

func TestLogger_NeverLogsHeaders(t *testing.T) {
	_, srv := serve(t, status(429, "retry-after", "1"), ok())
	var fields []map[string]any
	c := newClient(&recorder{}, Options{
		MaxRetries: 2,
		Logger: func(_ context.Context, _ string, f map[string]any) {
			fields = append(fields, f)
		},
	})
	do(t, c, "GET", srv.URL+"/domains", "", "Authorization", "Bearer re_secret")
	if len(fields) != 1 {
		t.Fatalf("log calls = %d, want 1", len(fields))
	}
	bad := regexp.MustCompile(`(?i)auth|header|body`)
	for _, k := range []string{"method", "path", "attempt", "wait"} {
		if _, ok := fields[0][k]; !ok {
			t.Errorf("missing field %q in %v", k, fields[0])
		}
	}
	for k, v := range fields[0] {
		if bad.MatchString(k) || strings.Contains(strings.ToLower(toString(v)), "re_secret") {
			t.Errorf("field %q=%v must not be logged", k, v)
		}
	}
}

func toString(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}
