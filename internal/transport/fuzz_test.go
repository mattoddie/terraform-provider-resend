package transport

import (
	"io"
	"net/http"
	"strings"
	"testing"
)

// FuzzRateLimitResponse checks that no 429 response can make the provider
// wait for a negative or excessive time, or change the body the caller sees.
func FuzzRateLimitResponse(f *testing.F) {
	f.Add("2", "", `{"name":"rate_limit_exceeded"}`, uint8(0))
	f.Add("", "0.5", `{"name":"daily_quota_exceeded"}`, uint8(1))
	f.Add("60", "61", `{"name":"monthly_quota_exceeded"}`, uint8(3))
	f.Add("-1", "NaN", "not JSON", uint8(100))
	f.Add("1e308", "Inf", "", uint8(255))
	f.Add("Wed, 21 Oct 2026 07:28:00 GMT", "0x1p-2", `{"name":1}`, uint8(10))
	f.Fuzz(func(t *testing.T, retryAfter, reset, body string, attempt uint8) {
		rt := &roundTripper{rand: func() float64 { return 0.999 }}
		h := http.Header{}
		h.Set("Retry-After", retryAfter)
		h.Set("RateLimit-Reset", reset)
		if wait, ok := rt.delay(h, int(attempt)); ok && (wait < 0 || wait > maxServerWait) {
			t.Errorf("Retry-After %q, RateLimit-Reset %q, attempt %d: wait %s, want 0 to %s", retryAfter, reset, attempt, wait, maxServerWait)
		}

		resp, retry, kind := peekQuota(&http.Response{Body: io.NopCloser(strings.NewReader(body))})
		if retry != (kind == "") {
			t.Errorf("body %q: retry %v with quota kind %q", body, retry, kind)
		}
		got, err := io.ReadAll(resp.Body)
		if err != nil {
			t.Fatal(err)
		}
		if string(got) != body {
			t.Errorf("body changed from %q to %q", body, got)
		}
	})
}
