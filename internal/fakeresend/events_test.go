package fakeresend

import (
	"net/http"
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
	if resp.StatusCode != http.StatusOK || sent["event"] != "user.created" {
		t.Errorf("send = %d %v", resp.StatusCode, sent)
	}
	if sends := s.Collection(EventSendsCollection).List(); len(sends) != 1 || sends[0]["email"] != "a@b.c" {
		t.Errorf("recorded sends = %v", sends)
	}
}
