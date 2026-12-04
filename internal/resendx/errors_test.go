package resendx_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/transport"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// perform drives a real response through the SDK and returns the error it
// produces, so tests pin the SDK's actual error shapes.
func perform(t *testing.T, status int, contentType, body string, hdr map[string]string) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if contentType != "" {
			w.Header().Set("Content-Type", contentType)
		}
		for k, v := range hdr {
			w.Header().Set(k, v)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	err := resendx.New(sdk).Do(context.Background(), http.MethodGet, "domains", nil, nil)
	if err == nil {
		t.Fatal("expected an error")
	}
	return err
}

func TestDescribe_DailyQuota(t *testing.T) {
	// The SDK drops the body's "name", so Resend's message wording is what
	// identifies the quota.
	err := perform(t, 429, "application/json",
		`{"name":"daily_quota_exceeded","message":"You have reached your daily email sending quota."}`, nil)
	var rl *resend.RateLimitError
	if !errors.As(err, &rl) {
		t.Fatalf("got %T, want *resend.RateLimitError", err)
	}
	s, _ := resendx.Describe(err)
	if want := "Resend daily sending quota exceeded"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

func TestDescribe_MonthlyQuota(t *testing.T) {
	err := perform(t, 429, "application/json",
		`{"name":"monthly_quota_exceeded","message":"You have reached your monthly email sending quota."}`, nil)
	s, _ := resendx.Describe(err)
	if want := "Resend monthly sending quota exceeded"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

func TestDescribe_QuotaByNameInMessage(t *testing.T) {
	for name, want := range map[string]string{
		"daily_quota_exceeded":   "Resend daily sending quota exceeded",
		"monthly_quota_exceeded": "Resend monthly sending quota exceeded",
	} {
		s, _ := resendx.Describe(&resend.RateLimitError{Message: name})
		if s != want {
			t.Errorf("%s: summary = %q, want %q", name, s, want)
		}
	}
}

func TestDescribe_RateLimit(t *testing.T) {
	err := perform(t, 429, "application/json",
		`{"name":"rate_limit_exceeded","message":"Too many requests. You can only make 2 requests per second."}`,
		map[string]string{"retry-after": "1"})
	s, d := resendx.Describe(err)
	if want := "Resend rate limit still exceeded after retries"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
	if !strings.Contains(d, "requests_per_second") {
		t.Fatalf("detail %q should suggest lowering requests_per_second", d)
	}
}

func TestDescribe_Unauthorized(t *testing.T) {
	err := perform(t, 401, "application/json", `{"statusCode":401,"name":"missing_api_key","message":"Missing API key"}`, nil)
	s, _ := resendx.Describe(err)
	if want := "Resend API key missing or invalid"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

func TestDescribe_SendingAccessKey(t *testing.T) {
	err := perform(t, 403, "application/json",
		`{"statusCode":403,"name":"restricted_api_key","message":"This API key is restricted to only send emails"}`, nil)
	s, d := resendx.Describe(err)
	if want := "Resend API key has sending access only"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
	want := "this API key has sending access only; managing Resend resources needs a full access key"
	if d != want {
		t.Fatalf("detail = %q, want %q", d, want)
	}
}

func TestDescribe_OtherAPIError(t *testing.T) {
	err := perform(t, 422, "application/json", `{"statusCode":422,"name":"validation_error","message":"The name is invalid"}`, nil)
	s, d := resendx.Describe(err)
	if want := "Resend API error (422 validation_error)"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
	if d != "The name is invalid" {
		t.Fatalf("detail = %q", d)
	}
}

func TestDescribe_Other403IsNotSendingAccess(t *testing.T) {
	err := perform(t, 403, "application/json", `{"statusCode":403,"name":"invalid_access","message":"Domain not verified"}`, nil)
	s, _ := resendx.Describe(err)
	if want := "Resend API error (403 invalid_access)"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

func TestDescribe_NonJSONErrorUsesStatusName(t *testing.T) {
	err := perform(t, 502, "text/html", `<html>bad gateway</html>`, nil)
	s, _ := resendx.Describe(err)
	if want := "Resend API error (502 Bad Gateway)"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

func TestDescribe_Generic(t *testing.T) {
	s, d := resendx.Describe(fmt.Errorf("dial tcp: boom"))
	if want := "Resend request failed"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
	if d != "dial tcp: boom" {
		t.Fatalf("detail = %q", d)
	}
}

func TestIsNotFoundAndConflict(t *testing.T) {
	nf := perform(t, 404, "application/json", `{"statusCode":404,"name":"not_found","message":"Domain not found"}`, nil)
	if !resendx.IsNotFound(nf) || resendx.IsConflict(nf) {
		t.Fatalf("404: IsNotFound=%v IsConflict=%v", resendx.IsNotFound(nf), resendx.IsConflict(nf))
	}
	// Wrapped errors still match.
	if !resendx.IsNotFound(fmt.Errorf("wrap: %w", nf)) {
		t.Fatal("wrapped 404 should match")
	}
	cf := perform(t, 409, "application/json", `{"statusCode":409,"name":"concurrent_idempotent_requests","message":"x"}`, nil)
	if !resendx.IsConflict(cf) || resendx.IsNotFound(cf) {
		t.Fatal("409 should be a conflict only")
	}
	if resendx.IsNotFound(nil) || resendx.IsNotFound(errors.New("x")) {
		t.Fatal("non-API errors are not 404")
	}
}

func TestDo_DecodesResponseAndSendsBody(t *testing.T) {
	var gotAuth, gotMethod, gotPath string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotMethod, gotPath = r.Header.Get("Authorization"), r.Method, r.URL.Path
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"id":"abc"}`))
	}))
	defer srv.Close()
	sdk := resend.NewCustomClient(srv.Client(), "re_key")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")

	var out struct {
		ID string `json:"id"`
	}
	err := resendx.New(sdk).Do(context.Background(), http.MethodPost, "things", map[string]string{"a": "b"}, &out)
	if err != nil {
		t.Fatal(err)
	}
	if out.ID != "abc" || gotAuth != "Bearer re_key" || gotMethod != "POST" || gotPath != "/things" {
		t.Fatalf("out=%+v auth=%q method=%q path=%q", out, gotAuth, gotMethod, gotPath)
	}
}

func TestDescribe_RestrictedWordingIsNotSendingAccess(t *testing.T) {
	err := perform(t, 403, "application/json", `{"statusCode":403,"name":"forbidden","message":"Domain access is restricted"}`, nil)
	s, _ := resendx.Describe(err)
	if want := "Resend API error (403 forbidden)"; s != want {
		t.Fatalf("summary = %q, want %q", s, want)
	}
}

// TestDescribe_QuotaThroughRealTransport drives the provider's transport and
// the SDK together: the quota is identified by the body's name, whatever the
// message says.
func TestDescribe_QuotaThroughRealTransport(t *testing.T) {
	for name, want := range map[string]string{
		"daily_quota_exceeded":   "Resend daily sending quota exceeded",
		"monthly_quota_exceeded": "Resend monthly sending quota exceeded",
	} {
		t.Run(name, func(t *testing.T) {
			var hits int
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				hits++
				w.Header().Set("Content-Type", "application/json")
				w.WriteHeader(429)
				_, _ = w.Write([]byte(`{"statusCode":429,"name":"` + name + `","message":"Too many"}`))
			}))
			defer srv.Close()
			hc := &http.Client{Transport: transport.New(http.DefaultTransport, transport.Options{RequestsPerSecond: 100, MaxRetries: 3})}
			sdk := resend.NewCustomClient(hc, "re_test")
			sdk.BaseURL, _ = url.Parse(srv.URL + "/")

			err := resendx.New(sdk).Do(context.Background(), http.MethodGet, "domains", nil, nil)
			s, _ := resendx.Describe(err)
			if s != want || hits != 1 {
				t.Fatalf("summary = %q (want %q), %d requests", s, want, hits)
			}
		})
	}
}
