package resendx_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// topicClient answers every request with body and records the request.
func topicClient(t *testing.T, body string, method, path, sent *string) *resendx.Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		*method, *path, *sent = r.Method, r.URL.RequestURI(), strings.TrimSpace(string(b))
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	sdk := resend.NewCustomClient(srv.Client(), "re_test")
	sdk.BaseURL, _ = url.Parse(srv.URL + "/")
	return resendx.New(sdk)
}

func TestCreateTopic_SendsVisibilityAndOmitsUnset(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"topic","id":"t1"}`, &method, &path, &sent)
	id, err := c.CreateTopic(context.Background(), resendx.CreateTopicRequest{
		Name: "News", DefaultSubscription: "opt_in", Visibility: "public",
	})
	if err != nil || id != "t1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if method != "POST" || path != "/topics" {
		t.Errorf("request = %s %s", method, path)
	}
	if want := `{"name":"News","default_subscription":"opt_in","visibility":"public"}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}
}

func TestGetTopic_ReadsVisibilityAndNullDescription(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"id":"t1","name":"News","description":null,"default_subscription":"opt_out","visibility":"private","created_at":"c"}`,
		&method, &path, &sent)
	got, err := c.GetTopic(context.Background(), "t1")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/topics/t1" || got.ID != "t1" || got.Description != nil || got.Visibility != "private" ||
		got.DefaultSubscription != "opt_out" || got.CreatedAt != "c" {
		t.Errorf("path = %s, topic = %+v", path, got)
	}
}

func TestUpdateTopic_ClearsDescriptionWithNull(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"topic","id":"t1"}`, &method, &path, &sent)
	if err := c.UpdateTopic(context.Background(), "t1", resendx.UpdateTopicRequest{Name: "News", Visibility: "private"}); err != nil {
		t.Fatal(err)
	}
	if method != "PATCH" || path != "/topics/t1" {
		t.Errorf("request = %s %s", method, path)
	}
	if want := `{"description":null,"name":"News","visibility":"private"}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}
	d := "About"
	if err := c.UpdateTopic(context.Background(), "t1", resendx.UpdateTopicRequest{Name: "News", Description: &d, Visibility: "public"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"description":"About","name":"News","visibility":"public"}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}
}

func TestListTopics_PassesCursorAndReadsVisibility(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"list","has_more":true,"data":[{"id":"a","name":"A","visibility":"public","default_subscription":"opt_in"}]}`,
		&method, &path, &sent)
	limit, after := 100, "x"
	got, more, err := c.ListTopics(context.Background(), &resend.ListOptions{Limit: &limit, After: &after})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/topics?after=x&limit=100" || !more || len(got) != 1 || got[0].Visibility != "public" {
		t.Errorf("path = %s, more = %v, topics = %+v", path, more, got)
	}
}
