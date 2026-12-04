package fakeresend

import (
	"net/http"
	"testing"
)

func TestAccount_UsageLogsAndGrants(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	if _, u := do(t, s, http.MethodGet, "usage", nil, ""); u["rate_limit"] == nil {
		t.Errorf("default usage = %v", u)
	}
	s.Seed(UsageCollection, map[string]any{"contacts": map[string]any{"used": 9, "limit": 10}})
	if _, u := do(t, s, http.MethodGet, "usage", nil, ""); u["contacts"].(map[string]any)["used"] != float64(9) || u["id"] != nil {
		t.Errorf("seeded usage = %v", u)
	}

	id := s.Seed(LogsCollection, map[string]any{"endpoint": "/emails", "request_body": map[string]any{"a": 1}})
	_, list := do(t, s, http.MethodGet, "logs", nil, "")
	if item := list["data"].([]any)[0].(map[string]any); item["id"] != id || item["request_body"] != nil {
		t.Errorf("list item = %v, want no body", item)
	}
	if _, l := do(t, s, http.MethodGet, "logs/"+id, nil, ""); l["request_body"] == nil {
		t.Errorf("log = %v, want the body", l)
	}

	gid := s.Seed(OAuthGrantsCollection, map[string]any{"client_id": "c", "revoked_at": nil})
	if resp, got := do(t, s, http.MethodDelete, "oauth/grants/"+gid, nil, ""); resp.StatusCode != http.StatusOK || got["revoked_at"] == nil {
		t.Errorf("revoke = %d %v", resp.StatusCode, got)
	}
	if resp, _ := do(t, s, http.MethodDelete, "oauth/grants/nope", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("revoke missing: %d, want 404", resp.StatusCode)
	}
}

func TestAccount_Metrics(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, m := do(t, s, http.MethodGet, "emails/metrics", nil, "")
	if len(m["metrics"].([]any)) != len(allMetrics) || m["data"] != nil || m["granularity"] != "daily" {
		t.Errorf("defaults = %v", m)
	}
	_, m = do(t, s, http.MethodGet, "emails/metrics?metrics=sent&dimensions=period", nil, "")
	if len(m["totals"].(map[string]any)) != 1 || len(m["data"].([]any)) != 1 {
		t.Errorf("grouped = %v", m)
	}
	if resp, _ := do(t, s, http.MethodGet, "emails/metrics?dimensions=email&broadcast_id=b", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("email with broadcast: %d, want 422", resp.StatusCode)
	}
}

func TestSeed_KeepsOrGeneratesID(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	if id := s.Seed("x", map[string]any{"id": "mine"}); id != "mine" {
		t.Errorf("id = %s", id)
	}
	id := s.Seed("x", map[string]any{"n": 1})
	if got, ok := s.Collection("x").Get(id); !ok || got["id"] != id {
		t.Errorf("generated id %s, stored %v", id, got)
	}
}
