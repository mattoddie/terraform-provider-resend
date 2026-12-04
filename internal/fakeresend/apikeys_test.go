package fakeresend

import (
	"net/http"
	"strings"
	"testing"
)

func TestAPIKeys_CreateReturnsTokenOnceAndListHidesIt(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	resp, created := do(t, s, http.MethodPost, "api-keys", nil, `{"name":"one"}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create: %d %v", resp.StatusCode, created)
	}
	id, _ := created["id"].(string)
	if token, _ := created["token"].(string); id == "" || !strings.HasPrefix(token, "re_") || len(token) < 20 {
		t.Fatalf("create response = %v, want id and a re_ token", created)
	}
	do(t, s, http.MethodPost, "api-keys", nil, `{"name":"two","permission":"sending_access"}`)

	_, page := do(t, s, http.MethodGet, "api-keys", nil, "")
	items := page["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("list = %v", page)
	}
	if first := items[0].(map[string]any); first["name"] != "two" {
		t.Errorf("list is not newest first: %v", items)
	}
	for _, it := range items {
		m := it.(map[string]any)
		if _, ok := m["token"]; ok {
			t.Errorf("list item has a token: %v", m)
		}
		if _, ok := m["permission"]; ok {
			t.Errorf("list item has a permission: %v", m)
		}
		if v, ok := m["last_used_at"]; !ok || v != nil {
			t.Errorf("last_used_at = %v (present %v), want null", v, ok)
		}
	}
	if resp, _ := do(t, s, http.MethodGet, "api-keys/"+id, nil, ""); resp.StatusCode == http.StatusOK {
		t.Error("GET /api-keys/{id} exists; the real API has none")
	}
}

func TestAPIKeys_CreateValidates(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, dom := do(t, s, http.MethodPost, "domains", nil, `{"name":"example.com"}`)
	for _, body := range []string{
		`{}`,
		`{"name":"x","permission":"admin"}`,
		`{"name":"x","domain_id":"` + dom["id"].(string) + `"}`,
		`{"name":"x","permission":"sending_access","domain_id":"00000000-0000-4000-8000-000000000000"}`,
	} {
		if resp, got := do(t, s, http.MethodPost, "api-keys", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	body := `{"name":"x","permission":"sending_access","domain_id":"` + dom["id"].(string) + `"}`
	if resp, got := do(t, s, http.MethodPost, "api-keys", nil, body); resp.StatusCode != http.StatusOK {
		t.Errorf("create sending_access with a domain: %d %v", resp.StatusCode, got)
	}
}

func TestAPIKeys_RenameDeleteAndUse(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, created := do(t, s, http.MethodPost, "api-keys", nil, `{"name":"old"}`)
	id := created["id"].(string)

	if resp, got := do(t, s, http.MethodPatch, "api-keys/"+id, nil, `{"name":"new"}`); resp.StatusCode != http.StatusOK || got["id"] != id {
		t.Fatalf("rename: %d %v", resp.StatusCode, got)
	}
	if !s.MarkAPIKeyUsed(id) {
		t.Fatal("MarkAPIKeyUsed: key not found")
	}
	_, page := do(t, s, http.MethodGet, "api-keys", nil, "")
	item := page["data"].([]any)[0].(map[string]any)
	if item["name"] != "new" || item["last_used_at"] == nil {
		t.Errorf("list item = %v, want renamed and used", item)
	}

	// A created key does not authenticate: only the fake's own key does.
	req, _ := http.NewRequest(http.MethodGet, s.URL()+"api-keys", nil)
	req.Header.Set("Authorization", "Bearer "+created["token"].(string))
	req.Header.Set("User-Agent", "fakeresend-test")
	if resp, err := http.DefaultClient.Do(req); err != nil {
		t.Fatal(err)
	} else {
		_ = resp.Body.Close()
		if resp.StatusCode == http.StatusOK {
			t.Error("a created key authenticated")
		}
	}

	if resp, _ := do(t, s, http.MethodDelete, "api-keys/"+id, nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("delete: %d", resp.StatusCode)
	}
	for _, m := range []string{http.MethodDelete, http.MethodPatch} {
		if resp, _ := do(t, s, m, "api-keys/"+id, nil, `{"name":"x"}`); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s after delete: %d, want 404", m, resp.StatusCode)
		}
	}
}
