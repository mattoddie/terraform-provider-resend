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

func templateClient(t *testing.T, body string, path *string) *resendx.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		*path = r.URL.EscapedPath()
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	return resendx.New(sdk)
}

func TestGetTemplate_AllFields(t *testing.T) {
	var path string
	c := templateClient(t, `{
		"object":"template","id":"t1","current_version_id":"v1","name":"Welcome","alias":"welcome",
		"from":"A <a@example.com>","subject":"Hi","reply_to":["r@example.com","s@example.com"],
		"html":"<p>x</p>","text":"x",
		"variables":[{"id":"v","key":"N","type":"number","fallback_value":12345678901234567890,"created_at":"c","updated_at":"u"}],
		"created_at":"c","updated_at":"u","status":"published","published_at":"p","has_unpublished_versions":true}`, &path)
	got, err := c.GetTemplate(context.Background(), "welcome")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/templates/welcome" {
		t.Errorf("path = %s", path)
	}
	if got.ID != "t1" || got.CurrentVersionID != "v1" || !got.HasUnpublishedVersions || got.Status != "published" ||
		got.PublishedAt == nil || *got.PublishedAt != "p" || got.Alias == nil || *got.Alias != "welcome" ||
		len(got.ReplyTo) != 2 || len(got.Variables) != 1 {
		t.Errorf("template = %+v", got)
	}
	if v := got.Variables[0]; string(v.FallbackValue) != "12345678901234567890" || v.Key != "N" || v.Type != "number" || v.ID != "v" {
		t.Errorf("variable = %+v, want the number's digits kept", v)
	}
}

func TestGetTemplate_NullsAndReplyToForms(t *testing.T) {
	for body, want := range map[string]int{
		`{"id":"t","reply_to":null,"alias":null,"published_at":null,"variables":null}`: 0,
		`{"id":"t","reply_to":"one@example.com"}`:                                      1,
		`{"id":"t"}`: 0,
	} {
		var path string
		got, err := templateClient(t, body, &path).GetTemplate(context.Background(), "t")
		if err != nil {
			t.Fatalf("%s: %v", body, err)
		}
		if len(got.ReplyTo) != want || got.Alias != nil || got.PublishedAt != nil || got.Variables != nil {
			t.Errorf("%s: template = %+v", body, got)
		}
	}
}

func TestGetTemplate_NotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"statusCode":404,"name":"not_found","message":"Template not found"}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	if _, err := resendx.New(sdk).GetTemplate(context.Background(), "x"); !resendx.IsNotFound(err) {
		t.Errorf("err = %v, want not found", err)
	}
}

func TestUpdateTemplate_NullsForClearedFields(t *testing.T) {
	var method, path string
	var body map[string]json.RawMessage
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		method, path = r.Method, r.URL.Path
		raw, _ := io.ReadAll(r.Body)
		if err := json.Unmarshal(raw, &body); err != nil {
			t.Errorf("body is not JSON: %q", raw)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"object":"template","id":"t1"}`))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	c := resendx.New(sdk)

	subject := "Hi"
	if err := c.UpdateTemplate(context.Background(), "t1", resendx.UpdateTemplateRequest{Name: "n", HTML: "x", Subject: &subject}); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPatch || path != "/templates/t1" {
		t.Errorf("request = %s %s", method, path)
	}
	want := map[string]string{"name": `"n"`, "html": `"x"`, "subject": `"Hi"`,
		"alias": "null", "from": "null", "reply_to": "null", "variables": "null"}
	for k, v := range want {
		if string(body[k]) != v {
			t.Errorf("body[%q] = %s, want %s", k, body[k], v)
		}
	}
	if _, ok := body["text"]; ok {
		t.Error("text sent although TextSet is false")
	}

	empty := ""
	_ = c.UpdateTemplate(context.Background(), "t1", resendx.UpdateTemplateRequest{Name: "n", HTML: "x", Text: &empty, TextSet: true,
		Variables: []*resend.TemplateVariable{{Key: "A", Type: "string"}}, ReplyTo: []string{"a@example.com"}})
	if string(body["text"]) != `""` || string(body["reply_to"]) != `["a@example.com"]` || string(body["variables"]) == "null" {
		t.Errorf("body = %v", body)
	}
	_ = c.UpdateTemplate(context.Background(), "t1", resendx.UpdateTemplateRequest{Name: "n", HTML: "x", TextSet: true})
	if string(body["text"]) != "null" {
		t.Errorf("text = %s, want null", body["text"])
	}
}
