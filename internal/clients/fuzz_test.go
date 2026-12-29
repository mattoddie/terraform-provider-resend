package clients

import (
	"net/url"
	"testing"
)

// FuzzParseBaseURL checks that requests, which carry the API key, go to the
// scheme and host of an accepted base URL, whatever else it contains.
func FuzzParseBaseURL(f *testing.F) {
	for _, s := range []string{
		"", "/", "https://", "api.resend.com", DefaultBaseURL, "https://api.resend.com",
		"http://localhost:8080/v1", "http://[::1]:80/", "https://user:pass@example.com/a/../b",
		"https://example.com?a=b", "https://example.com#frag", "https://example.com/%2f%2fevil.test",
	} {
		f.Add(s)
	}
	f.Fuzz(func(t *testing.T, raw string) {
		u, err := ParseBaseURL(raw)
		if err != nil {
			return
		}
		if u.Scheme == "" || u.Host == "" {
			t.Fatalf("ParseBaseURL(%q) accepted a URL without a scheme or host: %q", raw, u)
		}
		// As the SDK builds a request URL.
		got := u.ResolveReference(&url.URL{Path: "domains"})
		if got.Scheme != u.Scheme || got.Host != u.Host {
			t.Errorf("base URL %q sends requests to %q", raw, got)
		}
	})
}
