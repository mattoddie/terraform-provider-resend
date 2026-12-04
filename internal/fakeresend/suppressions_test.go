package fakeresend

import (
	"net/http"
	"net/url"
	"testing"
)

func TestSuppressions_AddIsAnUpsertAndLowercases(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	for _, body := range []string{`{}`, `{"email":"nope"}`, `{"email":"a@"}`, `{"email":"@b.com"}`} {
		if resp, got := do(t, s, http.MethodPost, "suppressions", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("add %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}

	_, first := do(t, s, http.MethodPost, "suppressions", nil, `{"email":"  Mixed@Example.COM "}`)
	if len(first) != 2 || first["id"] == nil {
		t.Errorf("add response = %v, want only object and id", first)
	}
	resp, again := do(t, s, http.MethodPost, "suppressions", nil, `{"email":"mixed@example.com"}`)
	if resp.StatusCode != http.StatusOK || again["id"] != first["id"] {
		t.Errorf("re-adding: %d %v, want 200 and the existing id %v", resp.StatusCode, again, first["id"])
	}
	if n := len(s.Collection(SuppressionsCollection).List()); n != 1 {
		t.Errorf("%d suppressions after re-adding, want 1", n)
	}

	_, got := do(t, s, http.MethodGet, "suppressions/"+first["id"].(string), nil, "")
	if got["email"] != "mixed@example.com" || got["origin"] != "manual" || got["source_id"] != nil || got["created_at"] == nil {
		t.Errorf("GET by id = %v, want lower-cased email, manual origin, null source_id", got)
	}
}

func TestSuppressions_GetAndDeleteByIDOrEmail(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, a := do(t, s, http.MethodPost, "suppressions", nil, `{"email":"a@example.com"}`)
	do(t, s, http.MethodPost, "suppressions", nil, `{"email":"b@example.com"}`)

	_, got := do(t, s, http.MethodGet, "suppressions/"+url.PathEscape("A@Example.com"), nil, "")
	if got["id"] != a["id"] {
		t.Errorf("GET by mixed-case email = %v, want id %v", got, a["id"])
	}
	if resp, del := do(t, s, http.MethodDelete, "suppressions/a@example.com", nil, ""); resp.StatusCode != http.StatusOK || del["deleted"] != true || del["id"] != a["id"] {
		t.Errorf("DELETE by email: %d %v", resp.StatusCode, del)
	}
	if resp, _ := do(t, s, http.MethodDelete, "suppressions/"+a["id"].(string), nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("DELETE again: %d, want 404", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "suppressions/a@example.com", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET removed: %d, want 404", resp.StatusCode)
	}
}

func TestSuppressions_ListFiltersByOrigin(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	do(t, s, http.MethodPost, "suppressions", nil, `{"email":"m@example.com"}`)
	s.Collection(SuppressionsCollection).Create(map[string]any{
		"email": "b@example.com", "origin": "bounce", "source_id": "src", "created_at": "2026-01-01 00:00:00+00",
	})

	_, all := do(t, s, http.MethodGet, "suppressions", nil, "")
	if n := len(all["data"].([]any)); n != 2 {
		t.Errorf("unfiltered list has %d items, want 2", n)
	}
	_, bounced := do(t, s, http.MethodGet, "suppressions?origin=bounce", nil, "")
	items := bounced["data"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["email"] != "b@example.com" {
		t.Errorf("origin=bounce list = %v, want the bounce only", items)
	}
	if resp, _ := do(t, s, http.MethodGet, "suppressions?origin=spam", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("origin=spam: %d, want 422", resp.StatusCode)
	}
}

func TestSuppressions_Batch(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, existing := do(t, s, http.MethodPost, "suppressions", nil, `{"email":"old@example.com"}`)

	for _, body := range []string{`{}`, `{"emails":[]}`, `{"emails":["ok@example.com","nope"]}`} {
		if resp, got := do(t, s, http.MethodPost, "suppressions/batch/add", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("add %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	if n := len(s.Collection(SuppressionsCollection).List()); n != 1 {
		t.Fatalf("%d suppressions after rejected batches, want 1", n)
	}

	_, added := do(t, s, http.MethodPost, "suppressions/batch/add", nil, `{"emails":["New@Example.com","new@example.com","OLD@example.com"]}`)
	data := added["data"].([]any)
	if len(data) != 2 || data[1].(map[string]any)["id"] != existing["id"] {
		t.Errorf("add = %v, want two entries, the second the existing id %v", added, existing["id"])
	}
	newID := data[0].(map[string]any)["id"].(string)
	if _, got := do(t, s, http.MethodGet, "suppressions/"+newID, nil, ""); got["email"] != "new@example.com" || got["origin"] != "manual" {
		t.Errorf("added suppression = %v", got)
	}

	for _, body := range []string{`{}`, `{"emails":["a@example.com"],"ids":["` + newID + `"]}`, `{"ids":["not-a-uuid"]}`, `{"ids":[]}`} {
		if resp, got := do(t, s, http.MethodPost, "suppressions/batch/remove", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("remove %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	_, removed := do(t, s, http.MethodPost, "suppressions/batch/remove", nil, `{"ids":["`+newID+`","d91cd9bd-1176-453e-8fc1-35364d380206"]}`)
	if d := removed["data"].([]any); len(d) != 1 || d[0].(map[string]any)["id"] != newID || d[0].(map[string]any)["deleted"] != true {
		t.Errorf("remove by id = %v, want only %s", removed, newID)
	}
	_, removed = do(t, s, http.MethodPost, "suppressions/batch/remove", nil, `{"emails":["Old@Example.com","gone@example.com"]}`)
	if d := removed["data"].([]any); len(d) != 1 || d[0].(map[string]any)["id"] != existing["id"] {
		t.Errorf("remove by email = %v, want only %v", removed, existing["id"])
	}
	if n := len(s.Collection(SuppressionsCollection).List()); n != 0 {
		t.Errorf("%d suppressions left, want 0", n)
	}
}
