package clients

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/diag"
)

func TestFromResource(t *testing.T) {
	var diags diag.Diagnostics
	if got := FromResource(nil, &diags); got != nil || diags.HasError() {
		t.Errorf("nil data: got %v, diags %v", got, diags)
	}

	want := &Clients{}
	if got := FromResource(want, &diags); got != want || diags.HasError() {
		t.Errorf("valid data: got %v, diags %v", got, diags)
	}

	if got := FromResource("nope", &diags); got != nil {
		t.Errorf("wrong type: got %v", got)
	}
	if !diags.HasError() || diags.Errors()[0].Summary() != "Unexpected provider data type" {
		t.Errorf("wrong type: diags %v", diags)
	}
}

func TestNew(t *testing.T) {
	c, err := New(Config{APIKey: "re_x", BaseURL: "http://localhost:1234/v1", RequestsPerSecond: 3, MaxRetries: 2, UserAgent: "ua"})
	if err != nil {
		t.Fatal(err)
	}
	if got := c.SDK.BaseURL.String(); got != "http://localhost:1234/v1/" {
		t.Errorf("base URL = %q, want a trailing slash added", got)
	}
	if c.SDK.UserAgent != "ua" || c.X == nil || c.RequestsPerSecond != 3 || c.MaxRetries != 2 {
		t.Errorf("clients = %+v", c)
	}

	for _, cfg := range []Config{
		{APIKey: "", BaseURL: "https://api.resend.com/"},
		{APIKey: "re_x", BaseURL: "not a url"},
		{APIKey: "re_x", BaseURL: "/relative"},
	} {
		if _, err := New(cfg); err == nil {
			t.Errorf("New(%+v) should fail", cfg)
		}
	}
}

func TestParseBaseURL(t *testing.T) {
	for in, want := range map[string]string{
		"https://api.resend.com":      "https://api.resend.com/",
		"https://api.resend.com/":     "https://api.resend.com/",
		"http://localhost:1234/v1":    "http://localhost:1234/v1/",
		"http://localhost:1234/v1/x/": "http://localhost:1234/v1/x/",
	} {
		u, err := ParseBaseURL(in)
		if err != nil || u.String() != want {
			t.Errorf("ParseBaseURL(%q) = %v, %v; want %q", in, u, err, want)
		}
	}
	for _, in := range []string{"", "not a url", "/relative", "api.resend.com", "https://"} {
		_, err := ParseBaseURL(in)
		if err == nil {
			t.Errorf("ParseBaseURL(%q) should fail", in)
			continue
		}
		want := `must be an absolute URL such as "https://api.resend.com/", got "` + in + `"`
		if err.Error() != want {
			t.Errorf("ParseBaseURL(%q) error = %q, want %q", in, err, want)
		}
	}
}

// TestBaseTransport checks the base transport bounds a stalled server while
// keeping http.DefaultTransport's proxy and dial settings.
func TestBaseTransport(t *testing.T) {
	bt := baseTransport()
	if bt.ResponseHeaderTimeout != ResponseHeaderTimeout || bt.TLSHandshakeTimeout <= 0 {
		t.Errorf("ResponseHeaderTimeout = %v, TLSHandshakeTimeout = %v", bt.ResponseHeaderTimeout, bt.TLSHandshakeTimeout)
	}
	if bt.Proxy == nil || bt.DialContext == nil {
		t.Error("baseTransport lost DefaultTransport's proxy or dialer")
	}
	if http.DefaultTransport.(*http.Transport).ResponseHeaderTimeout != 0 {
		t.Error("baseTransport changed http.DefaultTransport")
	}
}

// TestResponseHeaderTimeout checks a server that accepts a request and never
// answers fails the attempt instead of hanging.
func TestResponseHeaderTimeout(t *testing.T) {
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })

	bt := baseTransport()
	bt.ResponseHeaderTimeout = 50 * time.Millisecond
	c := &http.Client{Transport: bt}
	start := time.Now()
	resp, err := c.Get(srv.URL)
	if err == nil {
		_ = resp.Body.Close()
		t.Fatal("request to a silent server succeeded")
	}
	if d := time.Since(start); d > 5*time.Second {
		t.Errorf("request took %v, want it bounded by the timeout", d)
	}
}

// TestNew_RefusesRedirects checks a redirect is an error and the API key
// never reaches the redirect target, even on the same host over plain http.
func TestNew_RefusesRedirects(t *testing.T) {
	var targetAuth string
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetAuth = r.Header.Get("Authorization")
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[]}`))
	}))
	t.Cleanup(target.Close)
	origin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL+"/api-keys", http.StatusFound)
	}))
	t.Cleanup(origin.Close)

	c, err := New(Config{APIKey: "re_secret", BaseURL: origin.URL, RequestsPerSecond: 1000, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = c.SDK.ApiKeys.ListWithContext(context.Background())
	if err == nil || !strings.Contains(err.Error(), "redirect") {
		t.Errorf("err = %v, want a redirect error", err)
	}
	if targetAuth != "" {
		t.Errorf("the redirect target received Authorization %q", targetAuth)
	}
}

func TestIsPlaintextRemote(t *testing.T) {
	for raw, want := range map[string]bool{
		"https://api.resend.com/":    false,
		"http://api.example.com/":    true,
		"http://10.0.0.5:8080/":      true,
		"http://localhost:8080/":     false,
		"http://127.0.0.1:8080/":     false,
		"http://[::1]:8080/":         false,
		"https://proxy.example.com/": false,
	} {
		u, err := ParseBaseURL(raw)
		if err != nil {
			t.Fatal(err)
		}
		if got := IsPlaintextRemote(u); got != want {
			t.Errorf("IsPlaintextRemote(%s) = %v, want %v", raw, got, want)
		}
	}
}
