package fakeresend

import (
	"encoding/json"
	"net/http"
	"testing"
)

func TestSegments_FilterRoundTripAndUpdate(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	if resp, _ := do(t, s, http.MethodPost, "segments", nil, `{"name":"N","filter":[1]}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("array filter: %d, want 422", resp.StatusCode)
	}
	_, created := do(t, s, http.MethodPost, "segments", nil, `{"name":"N","filter":{"z":1,"a":{"y":true,"b":"c"}}}`)
	path := "segments/" + created["id"].(string)
	resp, got := do(t, s, http.MethodGet, path, nil, "")
	if resp.StatusCode != http.StatusOK || got["name"] != "N" || got["created_at"] == nil {
		t.Fatalf("GET = %d %v", resp.StatusCode, got)
	}
	// The filter comes back with its keys sorted, not as sent.
	if b, _ := json.Marshal(got["filter"]); string(b) != `{"a":{"b":"c","y":true},"z":1}` {
		t.Errorf("filter = %s", b)
	}
	_, list := do(t, s, http.MethodGet, "segments", nil, "")
	if item := list["data"].([]any)[0].(map[string]any); item["filter"] != nil || item["name"] != "N" {
		t.Errorf("list item = %v, want no filter", item)
	}

	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("PATCH without name: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodPatch, path, nil, `{"name":"M"}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["name"] != "M" || got["filter"] == nil {
		t.Errorf("after rename = %v, want name M and the filter kept", got)
	}

	_, plain := do(t, s, http.MethodPost, "segments", nil, `{"name":"P"}`)
	_, got = do(t, s, http.MethodGet, "segments/"+plain["id"].(string), nil, "")
	if v, has := got["filter"]; !has || v != nil {
		t.Errorf("segment without filter = %v, want filter null", got)
	}
}
