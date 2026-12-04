package fakeresend

import (
	"net/http"
	"strings"
	"testing"
)

func TestWebhooks_SecretOnGetNotList(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	resp, created := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://example.com/h","events":["email.sent"]}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id, _ := created["id"].(string)
	secret, _ := created["signing_secret"].(string)
	if id == "" || !strings.HasPrefix(secret, "whsec_") {
		t.Fatalf("create response = %v, want id and a whsec_ secret", created)
	}

	_, got := do(t, s, http.MethodGet, "webhooks/"+id, nil, "")
	if got["signing_secret"] != secret {
		t.Errorf("GET signing_secret = %v, want the created %s", got["signing_secret"], secret)
	}
	if got["status"] != "enabled" {
		t.Errorf("status = %v, want enabled", got["status"])
	}
	_, page := do(t, s, http.MethodGet, "webhooks", nil, "")
	if item := page["data"].([]any)[0].(map[string]any); item["signing_secret"] != nil {
		t.Errorf("list item has a signing_secret: %v", item)
	}

	_, rotated := do(t, s, http.MethodPost, "webhooks/"+id+"/signing-secret/rotate", nil, "")
	if rotated["signing_secret"] == secret || !strings.HasPrefix(rotated["signing_secret"].(string), "whsec_") {
		t.Errorf("rotate = %v, want a new whsec_ secret", rotated)
	}
	if _, got := do(t, s, http.MethodGet, "webhooks/"+id, nil, ""); got["signing_secret"] != rotated["signing_secret"] {
		t.Errorf("GET after rotate signing_secret = %v, want the rotated one", got["signing_secret"])
	}
}

func TestWebhooks_CreateAndUpdateValidate(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for _, body := range []string{`{}`, `{"endpoint":"https://e.com"}`, `{"endpoint":"https://e.com","events":[]}`} {
		if resp, got := do(t, s, http.MethodPost, "webhooks", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	_, created := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://e.com","events":["email.sent"]}`)
	path := "webhooks/" + created["id"].(string)
	for _, body := range []string{`{"status":"paused"}`, `{"events":[]}`, `{"endpoint":""}`} {
		if resp, got := do(t, s, http.MethodPatch, path, nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("patch %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"status":"disabled","events":["email.bounced"]}`); resp.StatusCode != http.StatusOK {
		t.Fatalf("patch: %d", resp.StatusCode)
	}
	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "disabled" || got["endpoint"] != "https://e.com" {
		t.Errorf("after patch = %v", got)
	}
}

func TestWebhooks_EventReplayOnlyForOwnEvents(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, a := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://a.com","events":["email.sent"]}`)
	_, b := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://b.com","events":["email.sent"]}`)
	const event = "5d3b7a1e-0000-4000-8000-000000000001"
	if !s.SeedWebhookEvent(a["id"].(string), event, "email.sent") || s.SeedWebhookEvent("nope", event, "email.sent") {
		t.Fatal("SeedWebhookEvent did not seed exactly for existing webhooks")
	}
	if resp, got := do(t, s, http.MethodPost, "webhooks/"+a["id"].(string)+"/events/"+event+"/replay", nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("replay: %d %v", resp.StatusCode, got)
	}
	if resp, _ := do(t, s, http.MethodPost, "webhooks/"+b["id"].(string)+"/events/"+event+"/replay", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("replay through another webhook: %d, want 404", resp.StatusCode)
	}
}

func TestWebhooks_EventsAndAttempts(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, a := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://a.com","events":["email.sent"]}`)
	_, b := do(t, s, http.MethodPost, "webhooks", nil, `{"endpoint":"https://b.com","events":["email.sent"]}`)
	hookA, hookB := a["id"].(string), b["id"].(string)
	s.SeedWebhookEvent(hookA, "msg_old", "email.sent")
	s.SeedWebhookEventWith(hookA, WebhookEventSeed{
		ID: "msg_new", Type: "email.bounced", Status: "attempting",
		Attempts: []WebhookAttemptSeed{{HTTPStatusCode: 500, Response: "down"}, {HTTPStatusCode: 503, Response: "still down"}},
	})
	s.SeedWebhookEvent(hookB, "msg_other", "email.sent")

	_, page := do(t, s, http.MethodGet, "webhooks/"+hookA+"/events", nil, "")
	data := page["data"].([]any)
	if len(data) != 2 || data[0].(map[string]any)["id"] != "msg_new" || data[1].(map[string]any)["id"] != "msg_old" {
		t.Fatalf("events = %v, want msg_new then msg_old", data)
	}
	if item := data[0].(map[string]any); item["status"] != "attempting" || item["type"] != "email.bounced" || item["payload"] != nil {
		t.Errorf("list item = %v, want status, type and no payload", item)
	}
	if resp, _ := do(t, s, http.MethodGet, "webhooks/"+hookA+"/events?before=msg_old", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("before: %d, want 422", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "webhooks/nope/events", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown webhook: %d, want 404", resp.StatusCode)
	}

	_, got := do(t, s, http.MethodGet, "webhooks/"+hookA+"/events/msg_new", nil, "")
	if got["object"] != "webhook_event" || got["next_attempt_at"] == nil || got["attempts"] != nil {
		t.Errorf("event = %v, want next_attempt_at set while attempting and no attempts", got)
	}
	if _, got := do(t, s, http.MethodGet, "webhooks/"+hookA+"/events/msg_old", nil, ""); got["next_attempt_at"] != nil {
		t.Errorf("delivered event next_attempt_at = %v, want null", got["next_attempt_at"])
	}

	_, attempts := do(t, s, http.MethodGet, "webhooks/"+hookA+"/events/msg_new/attempts", nil, "")
	list := attempts["data"].([]any)
	if len(list) != 2 || list[0].(map[string]any)["response"] != "still down" {
		t.Fatalf("attempts = %v, want the newest first", list)
	}
	if code := list[1].(map[string]any)["http_status_code"]; code != float64(500) {
		t.Errorf("http_status_code = %v, want 500", code)
	}
	if resp, _ := do(t, s, http.MethodGet, "webhooks/"+hookB+"/events/msg_new/attempts", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("attempts through another webhook: %d, want 404", resp.StatusCode)
	}
}
