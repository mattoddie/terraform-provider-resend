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

func TestUpdateDomain_SendsFalseAndCapabilities(t *testing.T) {
	var method, path string
	var body map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("request body is not JSON: %q", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"domain","id":"d1"}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")

	f, enforced, empty := false, "enforced", ""
	err := resendx.New(sdk).UpdateDomain(context.Background(), "d1", resendx.UpdateDomainRequest{
		OpenTracking:      &f,
		Tls:               &enforced,
		TrackingSubdomain: &empty,
		Capabilities:      &resend.DomainCapabilities{Sending: "enabled", Receiving: "disabled"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPatch || path != "/domains/d1" {
		t.Errorf("request = %s %s, want PATCH /domains/d1", method, path)
	}
	want := map[string]any{
		"open_tracking":      false,
		"tls":                "enforced",
		"tracking_subdomain": "",
		"capabilities":       map[string]any{"sending": "enabled", "receiving": "disabled"},
	}
	if len(body) != len(want) {
		t.Errorf("body = %v, want exactly %v (unset fields omitted)", body, want)
	}
	for k, v := range want {
		got, _ := json.Marshal(body[k])
		exp, _ := json.Marshal(v)
		if string(got) != string(exp) {
			t.Errorf("body[%q] = %s, want %s", k, got, exp)
		}
	}
}

func TestUpdateDomain_ReturnsAPIErrors(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"statusCode":404,"name":"not_found","message":"Domain not found"}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")

	err := resendx.New(sdk).UpdateDomain(context.Background(), "missing", resendx.UpdateDomainRequest{})
	if !resendx.IsNotFound(err) {
		t.Fatalf("err = %v, want a 404", err)
	}
}

func TestGetDomain_TrackingFlagsPresentOrOmitted(t *testing.T) {
	body := ""
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/domains/d1" {
			t.Errorf("request = %s %s, want GET /domains/d1", r.Method, r.URL.Path)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	x := resendx.New(sdk)

	body = `{"object":"domain","id":"d1","name":"example.com","status":"verified","open_tracking":true,"click_tracking":false,"records":[{"record":"SPF","type":"MX"}]}`
	d, err := x.GetDomain(context.Background(), "d1")
	if err != nil {
		t.Fatal(err)
	}
	if d.Name != "example.com" || d.Status != "verified" || len(d.Records) != 1 {
		t.Errorf("domain = %+v, want the SDK fields decoded", d.Domain)
	}
	if d.OpenTracking == nil || !*d.OpenTracking || d.ClickTracking == nil || *d.ClickTracking {
		t.Errorf("tracking = %v, %v; want true, false", d.OpenTracking, d.ClickTracking)
	}

	body = `{"object":"domain","id":"d1","name":"example.com","status":"verified"}`
	d, err = x.GetDomain(context.Background(), "d1")
	if err != nil {
		t.Fatal(err)
	}
	if d.OpenTracking != nil || d.ClickTracking != nil {
		t.Errorf("tracking = %v, %v; want nil for omitted fields", d.OpenTracking, d.ClickTracking)
	}
}

func TestDomainPaths_EscapeTheID(t *testing.T) {
	var paths []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.EscapedPath())
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"domain","id":"x"}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	x := resendx.New(sdk)

	id := "a/b?c#d%e"
	if _, err := x.GetDomain(context.Background(), id); err != nil {
		t.Fatal(err)
	}
	if err := x.UpdateDomain(context.Background(), id, resendx.UpdateDomainRequest{}); err != nil {
		t.Fatal(err)
	}
	want := "/domains/a%2Fb%3Fc%23d%25e"
	for i, p := range paths {
		if p != want {
			t.Errorf("request %d path = %q, want %q", i+1, p, want)
		}
	}
}

func TestListDomains_TrackingPointers(t *testing.T) {
	var query string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/domains" {
			t.Errorf("request = %s %s, want GET /domains", r.Method, r.URL.Path)
		}
		query = r.URL.RawQuery
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"list","has_more":true,"data":[
			{"id":"d1","name":"a.example.com","open_tracking":true,"click_tracking":false},
			{"id":"d2","name":"b.example.com"}]}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")

	limit, after := 2, "d0"
	got, more, err := resendx.New(sdk).ListDomains(context.Background(), &resend.ListOptions{Limit: &limit, After: &after})
	if err != nil {
		t.Fatal(err)
	}
	if query != "limit=2&after=d0" && query != "after=d0&limit=2" {
		t.Errorf("query = %q", query)
	}
	if !more || len(got) != 2 || got[0].Id != "d1" || got[1].Name != "b.example.com" {
		t.Fatalf("got %+v, more %v", got, more)
	}
	if got[0].OpenTracking == nil || !*got[0].OpenTracking || got[0].ClickTracking == nil || *got[0].ClickTracking {
		t.Errorf("d1 tracking = %v, %v; want true, false", got[0].OpenTracking, got[0].ClickTracking)
	}
	if got[1].OpenTracking != nil || got[1].ClickTracking != nil {
		t.Errorf("d2 tracking = %v, %v; want nil, nil", got[1].OpenTracking, got[1].ClickTracking)
	}
}
