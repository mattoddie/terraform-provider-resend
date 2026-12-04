package resendx_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// recordingClient answers every request with body and records the last
// request.
func recordingClient(t *testing.T, body string, got **http.Request, sent *string) *resendx.Client {
	t.Helper()
	return recordingClientWithHeaders(t, body, nil, got, sent)
}

// recordingClientWithHeaders is recordingClient also setting the response
// headers hdr.
func recordingClientWithHeaders(t *testing.T, body string, hdr map[string]string, got **http.Request, sent *string) *resendx.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*got, *sent = r, string(b)
		for k, v := range hdr {
			w.Header().Set(k, v)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	return resendx.New(sdk)
}

func TestSendEmail_SendsBodyAsItIsWithKey(t *testing.T) {
	var req *http.Request
	var sent string
	c := recordingClient(t, `{"id":"e1"}`, &req, &sent)
	body := json.RawMessage(`{"from":"a","html":"\u003cp\u003e","to":["b"]}`)
	id, err := c.SendEmail(context.Background(), body, "k1")
	if err != nil || id != "e1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if req.Method != "POST" || req.URL.Path != "/emails" || req.Header.Get("Idempotency-Key") != "k1" {
		t.Errorf("request = %s %s key %q", req.Method, req.URL.Path, req.Header.Get("Idempotency-Key"))
	}
	if sent != string(body)+"\n" {
		t.Errorf("body = %q, want %s as it is", sent, body)
	}
}

func TestSendEvent_SendsBodyAsItIsWithKey(t *testing.T) {
	var req *http.Request
	var sent string
	c := recordingClientWithHeaders(t, `{"object":"event","event":"user.created"}`,
		map[string]string{"Idempotent-Replayed": "true"}, &req, &sent)
	body := json.RawMessage(`{"event":"user.created","email":"a@b.c","payload":{"n":12345678901234567890}}`)
	resp, err := c.SendEvent(context.Background(), body, "order/123")
	if err != nil {
		t.Fatal(err)
	}
	if got := resp.Header.Get("Idempotent-Replayed"); got != "true" {
		t.Errorf("Idempotent-Replayed = %q, want the response header", got)
	}
	if req.Method != "POST" || req.URL.Path != "/events/send" || req.Header.Get("Idempotency-Key") != "order/123" {
		t.Errorf("request = %s %s key %q", req.Method, req.URL.Path, req.Header.Get("Idempotency-Key"))
	}
	if sent != string(body)+"\n" {
		t.Errorf("body = %q, want %s as it is", sent, body)
	}
}

func TestSendEmailBatch_ReturnsIDsInOrder(t *testing.T) {
	var req *http.Request
	var sent string
	c := recordingClient(t, `{"data":[{"id":"e1"},{"id":"e2"}]}`, &req, &sent)
	ids, err := c.SendEmailBatch(context.Background(), json.RawMessage(`[{},{}]`), "k2")
	if err != nil || len(ids) != 2 || ids[0] != "e1" || ids[1] != "e2" {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}
	if req.URL.Path != "/emails/batch" || req.Header.Get("Idempotency-Key") != "k2" {
		t.Errorf("request = %s key %q", req.URL.Path, req.Header.Get("Idempotency-Key"))
	}
}

func TestGetMetrics_Query(t *testing.T) {
	var req *http.Request
	var sent string
	c := recordingClient(t, `{"start_date":"s","end_date":"e","granularity":"daily","metrics":["sent"],"dimensions":[],"totals":{"sent":3}}`, &req, &sent)
	m, err := c.GetMetrics(context.Background(), resendx.MetricsQuery{
		StartDate: "2026-11-01", Metrics: []string{"sent", "opened"}, DomainID: []string{"d1", "d2"},
	})
	if err != nil || m.Totals["sent"] != 3 {
		t.Fatalf("metrics = %+v, err = %v", m, err)
	}
	if got, want := req.URL.RawQuery, "domain_id=d1%2Cd2&metrics=sent%2Copened&start_date=2026-11-01"; got != want {
		t.Errorf("query = %s, want %s", got, want)
	}
	if _, err := c.GetMetrics(context.Background(), resendx.MetricsQuery{}); err != nil || req.URL.RawQuery != "" {
		t.Errorf("empty query = %q, err = %v", req.URL.RawQuery, err)
	}
}

func TestGetUsage_NullLimitStaysNull(t *testing.T) {
	var req *http.Request
	var sent string
	c := recordingClient(t, `{"segments":{"used":1,"limit":null},"contacts":{"used":2,"limit":10}}`, &req, &sent)
	u, err := c.GetUsage(context.Background())
	if err != nil || u.Segments.Limit != nil || *u.Contacts.Limit != 10 {
		t.Fatalf("usage = %+v, err = %v", u, err)
	}
}
