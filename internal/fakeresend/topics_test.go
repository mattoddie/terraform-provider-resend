package fakeresend

import (
	"net/http"
	"strings"
	"testing"
)

func TestTopics_CreateDefaultsAndValidation(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	for _, body := range []string{
		`{"default_subscription":"opt_in"}`,
		`{"name":"N"}`,
		`{"name":"N","default_subscription":"maybe"}`,
		`{"name":"` + strings.Repeat("a", 51) + `","default_subscription":"opt_in"}`,
		`{"name":"N","default_subscription":"opt_in","description":"` + strings.Repeat("a", 201) + `"}`,
		`{"name":"N","default_subscription":"opt_in","visibility":"hidden"}`,
	} {
		if resp, got := do(t, s, http.MethodPost, "topics", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %.60s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}

	_, created := do(t, s, http.MethodPost, "topics", nil, `{"name":"N","default_subscription":"opt_out"}`)
	if len(created) != 2 || created["id"] == nil {
		t.Errorf("create response = %v, want only object and id", created)
	}
	_, got := do(t, s, http.MethodGet, "topics/"+created["id"].(string), nil, "")
	if got["visibility"] != "private" || got["description"] != nil || got["default_subscription"] != "opt_out" || got["created_at"] == nil {
		t.Errorf("GET = %v, want private visibility, null description", got)
	}
	// Names are not unique.
	if resp, _ := do(t, s, http.MethodPost, "topics", nil, `{"name":"N","default_subscription":"opt_out"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("duplicate name: %d, want 200", resp.StatusCode)
	}
}

func TestTopics_UpdateNullClearsDescriptionAndKeepsSubscription(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, created := do(t, s, http.MethodPost, "topics", nil, `{"name":"N","default_subscription":"opt_in","description":"D","visibility":"public"}`)
	path := "topics/" + created["id"].(string)

	do(t, s, http.MethodPatch, path, nil, `{"name":"M"}`)
	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["name"] != "M" || got["description"] != "D" || got["visibility"] != "public" {
		t.Errorf("absent fields changed: %v", got)
	}
	do(t, s, http.MethodPatch, path, nil, `{"name":"M","description":null,"visibility":"private","default_subscription":"opt_out"}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["description"] != nil || got["visibility"] != "private" || got["default_subscription"] != "opt_in" {
		t.Errorf("after null description = %v, want null description and unchanged default_subscription", got)
	}
	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"name":null}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("null name: %d, want 422", resp.StatusCode)
	}
}

func TestTopics_NotFoundAndDelete(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for _, m := range []string{http.MethodGet, http.MethodPatch, http.MethodDelete} {
		if resp, _ := do(t, s, m, "topics/nope", nil, `{}`); resp.StatusCode != http.StatusNotFound {
			t.Errorf("%s: %d, want 404", m, resp.StatusCode)
		}
	}
}
