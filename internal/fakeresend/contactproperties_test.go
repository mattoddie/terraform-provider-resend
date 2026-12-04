package fakeresend

import (
	"net/http"
	"testing"
)

func TestContactProperties_CreateValidation(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for _, body := range []string{
		`{"type":"string"}`,
		`{"key":"k"}`,
		`{"key":"bad key","type":"string"}`,
		`{"key":"k","type":"boolean"}`,
		`{"key":"k","type":"string","fallback_value":5}`,
		`{"key":"k","type":"number","fallback_value":"5"}`,
		`{"key":"k","type":"number","fallback_value":true}`,
	} {
		if resp, got := do(t, s, http.MethodPost, "contact-properties", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	if resp, _ := do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"k","type":"string","fallback_value":null}`); resp.StatusCode != http.StatusOK {
		t.Errorf("null fallback: %d, want 200", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"k","type":"number"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate key: %d, want 409", resp.StatusCode)
	}
}

func TestContactProperties_FallbackTypesAndPatch(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, num := do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"age","type":"number","fallback_value":30}`)
	_, str := do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"city","type":"string"}`)

	_, got := do(t, s, http.MethodGet, "contact-properties/"+num["id"].(string), nil, "")
	if got["fallback_value"] != float64(30) || got["type"] != "number" || got["created_at"] == nil {
		t.Errorf("number property = %v, want a JSON number fallback", got)
	}
	_, got = do(t, s, http.MethodGet, "contact-properties/"+str["id"].(string), nil, "")
	if v, present := got["fallback_value"]; !present || v != nil {
		t.Errorf("string property = %v, want fallback_value null", got)
	}

	path := "contact-properties/" + num["id"].(string)
	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"fallback_value":"x"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("mismatched patch: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodPatch, path, nil, `{}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["fallback_value"] != float64(30) {
		t.Errorf("empty patch changed the fallback: %v", got)
	}
	do(t, s, http.MethodPatch, path, nil, `{"fallback_value":null}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["fallback_value"] != nil {
		t.Errorf("null patch left the fallback: %v", got)
	}
	do(t, s, http.MethodPatch, path, nil, `{"key":"other","type":"string","fallback_value":7}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["key"] != "age" || got["type"] != "number" || got["fallback_value"] != float64(7) {
		t.Errorf("key and type changed or fallback not set: %v", got)
	}
}
