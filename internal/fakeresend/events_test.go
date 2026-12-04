package fakeresend

import (
	"net/http"
	"strings"
	"testing"
)

func TestEvents_NameLookupSchemaAndSend(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	if resp, _ := do(t, s, http.MethodPost, "events", nil, `{"name":"resend:x"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("reserved name: %d, want 422", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "events", nil, `{"name":"a","schema":{"p":"text"}}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("unknown schema type: %d, want 422", resp.StatusCode)
	}
	_, created := do(t, s, http.MethodPost, "events", nil, `{"name":"user.created","schema":{"plan":"string"}}`)
	id := created["id"].(string)
	if resp, _ := do(t, s, http.MethodPost, "events", nil, `{"name":"user.created"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate name: %d, want 409", resp.StatusCode)
	}

	// GET by name finds the same event.
	resp, got := do(t, s, http.MethodGet, "events/user.created", nil, "")
	if resp.StatusCode != http.StatusOK || got["id"] != id || got["schema"].(map[string]any)["plan"] != "string" {
		t.Fatalf("GET by name = %d %v", resp.StatusCode, got)
	}
	if v, has := got["updated_at"]; !has || v != nil {
		t.Errorf("updated_at = %v, want null before the first update", v)
	}

	// PATCH with schema null clears it.
	do(t, s, http.MethodPatch, "events/"+id, nil, `{"schema":null}`)
	_, got = do(t, s, http.MethodGet, "events/"+id, nil, "")
	if v, has := got["schema"]; !has || v != nil || got["updated_at"] == nil {
		t.Errorf("after clearing = %v, want schema null and updated_at set", got)
	}

	if resp, _ := do(t, s, http.MethodPost, "events/send", nil, `{"event":"user.created","contact_id":"c","email":"a@b.c"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("both contact_id and email: %d, want 422", resp.StatusCode)
	}
	resp, sent := do(t, s, http.MethodPost, "events/send", nil, `{"event":"user.created","email":"A@B.C","payload":{"n":1}}`)
	if resp.StatusCode != http.StatusAccepted || sent["event"] != "user.created" {
		t.Errorf("send = %d %v", resp.StatusCode, sent)
	}
	if sends := s.Collection(EventSendsCollection).List(); len(sends) != 1 || sends[0]["email"] != "a@b.c" {
		t.Errorf("recorded sends = %v", sends)
	}
}

func TestEvents_SendIdempotencyKey(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	key := map[string]string{"Idempotency-Key": "order/123"}
	send := func(body string, hdr map[string]string) string {
		resp, got := do(t, s, http.MethodPost, "events/send", hdr, body)
		if resp.StatusCode != http.StatusAccepted {
			t.Fatalf("send %s: %d %v", body, resp.StatusCode, got)
		}
		return resp.Header.Get("Idempotent-Replayed")
	}
	sends := func() int { return len(s.Collection(EventSendsCollection).List()) }

	if r := send(`{"event":"user.created","email":"A@b.c","payload":{"n":1}}`, key); r != "false" || sends() != 1 {
		t.Fatalf("first send: replayed %q, %d sends", r, sends())
	}
	// Same key, event and contact (email compared case-insensitively), even
	// with another payload: replayed, nothing sent.
	if r := send(`{"event":"user.created","email":"a@B.c","payload":{"n":2}}`, key); r != "true" || sends() != 1 {
		t.Errorf("repeat: replayed %q, %d sends, want true and 1", r, sends())
	}
	// Another event, or the contact by ID, is a separate request.
	send(`{"event":"user.updated","email":"a@b.c"}`, key)
	send(`{"event":"user.created","contact_id":"c1"}`, key)
	if sends() != 3 {
		t.Errorf("%d sends, want 3", sends())
	}
	// Without a key every send counts.
	if r := send(`{"event":"user.created","email":"a@b.c"}`, nil); r != "" || sends() != 4 {
		t.Errorf("no key: replayed %q, %d sends", r, sends())
	}
	if resp, _ := do(t, s, http.MethodPost, "events/send", map[string]string{"Idempotency-Key": strings.Repeat("k", 257)},
		`{"event":"user.created","email":"a@b.c"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("257-character key: %d, want 422", resp.StatusCode)
	}
}
