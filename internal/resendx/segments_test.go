package resendx_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestCreateSegment_SendsFilterAndOmitsUnset(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"segment","id":"s1","name":"VIP"}`, &method, &path, &sent)
	id, err := c.CreateSegment(context.Background(), resendx.CreateSegmentRequest{
		Name: "VIP", Filter: json.RawMessage(`{"b":1,"a":[true]}`),
	})
	if err != nil || id != "s1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if method != "POST" || path != "/segments" {
		t.Errorf("request = %s %s", method, path)
	}
	if want := `{"name":"VIP","filter":{"b":1,"a":[true]}}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}

	if _, err := c.CreateSegment(context.Background(), resendx.CreateSegmentRequest{Name: "All"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"name":"All"}`; sent != want {
		t.Errorf("body without filter = %s, want %s", sent, want)
	}
}

func TestGetSegment_ReadsFilter(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"segment","id":"s1","name":"VIP","filter":{"a":1},"created_at":"c"}`,
		&method, &path, &sent)
	got, err := c.GetSegment(context.Background(), "s1")
	if err != nil {
		t.Fatal(err)
	}
	if method != "GET" || path != "/segments/s1" || got.ID != "s1" || got.Name != "VIP" ||
		string(got.Filter) != `{"a":1}` || got.CreatedAt != "c" {
		t.Errorf("%s %s, segment = %+v", method, path, got)
	}
}

func TestListSegments_Paginates(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"list","has_more":true,"data":[{"id":"s1","name":"A","created_at":"c"}]}`,
		&method, &path, &sent)
	limit, after := 100, "s0"
	got, more, err := c.ListSegments(context.Background(), &resend.ListOptions{Limit: &limit, After: &after})
	if err != nil {
		t.Fatal(err)
	}
	if path != "/segments?after=s0&limit=100" || !more || len(got) != 1 || got[0].ID != "s1" {
		t.Errorf("path = %s, more = %v, got = %+v", path, more, got)
	}
}

func TestUpdateSegment_SendsName(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"segment","id":"s1"}`, &method, &path, &sent)
	if err := c.UpdateSegment(context.Background(), "s1", resendx.UpdateSegmentRequest{Name: "New"}); err != nil {
		t.Fatal(err)
	}
	if method != "PATCH" || path != "/segments/s1" || sent != `{"name":"New"}` {
		t.Errorf("request = %s %s %s", method, path, sent)
	}
}

func TestHasFilter(t *testing.T) {
	for raw, want := range map[string]bool{
		``:            false,
		`null`:        false,
		`{}`:          false,
		`{"a":1}`:     true,
		`not json`:    false,
		`[{"a":"b"}]`: true,
	} {
		if got := resendx.HasFilter(json.RawMessage(raw)); got != want {
			t.Errorf("HasFilter(%q) = %v, want %v", raw, got, want)
		}
	}
}

func TestUpdateContact_SendsNullsForCleared(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"contact","id":"c1"}`, &method, &path, &sent)
	first, unsub := "Ada", false
	err := c.UpdateContact(context.Background(), "c1", resendx.UpdateContactRequest{
		Email: "a@example.com", FirstName: &first, Unsubscribed: &unsub,
		Properties: map[string]any{"city": "London", "age": float64(36), "gone": nil},
	})
	if err != nil {
		t.Fatal(err)
	}
	want := `{"email":"a@example.com","first_name":"Ada","last_name":null,` +
		`"properties":{"age":36,"city":"London","gone":null},"unsubscribed":false}`
	if method != "PATCH" || path != "/contacts/c1" || sent != want {
		t.Errorf("request = %s %s\n%s\nwant %s", method, path, sent, want)
	}

	if err := c.UpdateContact(context.Background(), "c1", resendx.UpdateContactRequest{Email: "a@example.com"}); err != nil {
		t.Fatal(err)
	}
	if want := `{"email":"a@example.com","first_name":null,"last_name":null}`; sent != want {
		t.Errorf("minimal body = %s, want %s", sent, want)
	}
}
