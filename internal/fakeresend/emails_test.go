package fakeresend

import (
	"net/http"
	"testing"
)

func TestEmails_IdempotencyKey(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	key := map[string]string{"Idempotency-Key": "k1"}
	const body = `{"from":"a@example.com","to":["b@example.com"],"subject":"Hi","text":"Hi"}`

	_, first := do(t, s, http.MethodPost, "emails", key, body)
	resp, again := do(t, s, http.MethodPost, "emails", key, body)
	if resp.StatusCode != http.StatusOK || again["id"] != first["id"] {
		t.Errorf("repeat = %d %v, want the first response %v", resp.StatusCode, again, first)
	}
	if n := len(s.Collection(EmailsCollection).List()); n != 1 {
		t.Errorf("%d emails sent, want 1", n)
	}
	if resp, _ := do(t, s, http.MethodPost, "emails", key, `{"from":"a@example.com","to":["c@example.com"],"subject":"Hi","text":"Hi"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("same key, other body: %d, want 409", resp.StatusCode)
	}
	// Without a key every request sends.
	do(t, s, http.MethodPost, "emails", nil, body)
	do(t, s, http.MethodPost, "emails", nil, body)
	if n := len(s.Collection(EmailsCollection).List()); n != 3 {
		t.Errorf("%d emails sent, want 3", n)
	}
}

func TestEmails_Validation(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for name, body := range map[string]string{
		"template with html":  `{"from":"a@x.com","to":["b@x.com"],"html":"<p/>","template":{"id":"t"}}`,
		"no content":          `{"from":"a@x.com","to":["b@x.com"],"subject":"Hi"}`,
		"no subject":          `{"from":"a@x.com","to":["b@x.com"],"text":"Hi"}`,
		"no recipients":       `{"from":"a@x.com","to":[],"subject":"Hi","text":"Hi"}`,
		"content and path":    `{"from":"a@x.com","to":["b@x.com"],"subject":"Hi","text":"Hi","attachments":[{"content":"aGk=","path":"https://x"}]}`,
		"content not base64":  `{"from":"a@x.com","to":["b@x.com"],"subject":"Hi","text":"Hi","attachments":[{"content":"!!"}]}`,
		"template without id": `{"from":"a@x.com","to":["b@x.com"],"template":{}}`,
		"empty template id":   `{"from":"a@x.com","to":["b@x.com"],"template":{"id":""}}`,
		"no from":             `{"to":["b@x.com"],"subject":"Hi","text":"Hi"}`,
		"no from in template": `{"to":["b@x.com"],"template":{"id":"t"}}`,
	} {
		if resp, _ := do(t, s, http.MethodPost, "emails", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", name, resp.StatusCode)
		}
	}
	// A template brings its own subject.
	if resp, _ := do(t, s, http.MethodPost, "emails", nil, `{"from":"a@x.com","to":["b@x.com"],"template":{"id":"t"}}`); resp.StatusCode != http.StatusOK {
		t.Errorf("template without subject: %d, want 200", resp.StatusCode)
	}
	// A template with a sender brings its from.
	s.Seed(TemplatesCollection, map[string]any{"id": "tf", "alias": "with-from", "from": "Acme <t@x.com>"})
	resp, sent := do(t, s, http.MethodPost, "emails", nil, `{"to":["b@x.com"],"template":{"id":"with-from"}}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("template with from: %d %v, want 200", resp.StatusCode, sent)
	}
	if _, got := do(t, s, http.MethodGet, "emails/"+sent["id"].(string), nil, ""); got["from"] != "Acme <t@x.com>" {
		t.Errorf("from = %v, want the template's", got["from"])
	}
	for name, body := range map[string]string{
		"attachments": `[{"from":"a@x.com","to":["b@x.com"],"subject":"Hi","text":"Hi","attachments":[{"path":"https://x"}]}]`,
		"empty":       `[]`,
	} {
		if resp, _ := do(t, s, http.MethodPost, "emails/batch", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("batch %s: %d, want 422", name, resp.StatusCode)
		}
	}
	// Batch emails can be scheduled.
	resp, batch := do(t, s, http.MethodPost, "emails/batch", nil, `[{"from":"a@x.com","to":["b@x.com"],"subject":"Hi","text":"Hi","scheduled_at":"in 1 hour"}]`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("batch with scheduled_at: %d %v, want 200", resp.StatusCode, batch)
	}
	id := batch["data"].([]any)[0].(map[string]any)["id"].(string)
	if _, got := do(t, s, http.MethodGet, "emails/"+id, nil, ""); got["last_event"] != "scheduled" {
		t.Errorf("batch email last_event = %v, want scheduled", got["last_event"])
	}
}

func TestEmails_ScheduleAttachmentsAndReceived(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, sent := do(t, s, http.MethodPost, "emails", nil,
		`{"from":"a@x.com","to":["b@x.com"],"subject":"Hi","text":"Hi","scheduled_at":"in 1 hour","attachments":[{"filename":"a.txt","content":"aGk="}]}`)
	id := sent["id"].(string)

	_, got := do(t, s, http.MethodGet, "emails/"+id, nil, "")
	if got["last_event"] != "scheduled" || got["attachments"] != nil {
		t.Errorf("GET = %v, want scheduled and no attachments", got)
	}
	_, list := do(t, s, http.MethodGet, "emails/"+id+"/attachments", nil, "")
	data := list["data"].([]any)
	if len(data) != 1 || data[0].(map[string]any)["filename"] != "a.txt" || data[0].(map[string]any)["download_url"] == nil {
		t.Errorf("attachments = %v", list)
	}

	if resp, _ := do(t, s, http.MethodPatch, "emails/"+id, nil, `{"scheduled_at":"in 2 hours"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("reschedule: %d", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "emails/"+id+"/cancel", nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("cancel: %d", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "emails/"+id+"/cancel", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("cancel a canceled email: %d, want 422", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPatch, "emails/"+id, nil, `{"scheduled_at":"in 3 hours"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("reschedule a canceled email: %d, want 422", resp.StatusCode)
	}

	rid := s.Seed(ReceivedEmailsCollection, map[string]any{"id": "r1", "subject": "In"})
	if resp, got := do(t, s, http.MethodGet, "emails/receiving/"+rid, nil, ""); resp.StatusCode != http.StatusOK || got["subject"] != "In" {
		t.Errorf("received = %d %v", resp.StatusCode, got)
	}
	if resp, _ := do(t, s, http.MethodGet, "emails/receiving/nope", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing received email: %d, want 404", resp.StatusCode)
	}
}
