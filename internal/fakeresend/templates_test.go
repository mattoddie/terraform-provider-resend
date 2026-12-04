package fakeresend

import (
	"net/http"
	"testing"
)

func newTemplate(t *testing.T, s *Server, body string) string {
	t.Helper()
	resp, got := do(t, s, http.MethodPost, "templates", nil, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create: %d %v", resp.StatusCode, got)
	}
	return got["id"].(string)
}

func TestTemplates_DraftUntilPublished(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"Welcome","alias":"welcome","html":"<p>Hello</p>","reply_to":"a@example.com","variables":[{"key":"NAME","type":"string","fallback_value":"friend"}]}`)

	_, got := do(t, s, http.MethodGet, "templates/"+id, nil, "")
	if got["status"] != "draft" || got["published_at"] != nil || got["has_unpublished_versions"] != true {
		t.Errorf("new template = %v, want an unpublished draft", got)
	}
	if got["text"] != "Hello" {
		t.Errorf("text = %v, want it generated from html", got["text"])
	}
	if rt, _ := got["reply_to"].([]any); len(rt) != 1 || rt[0] != "a@example.com" {
		t.Errorf("reply_to = %v, want a list", got["reply_to"])
	}
	if got["from"] != nil || got["subject"] != nil {
		t.Errorf("unset from and subject = %v, %v, want null", got["from"], got["subject"])
	}
	draftVersion := got["current_version_id"]

	if resp, _ := do(t, s, http.MethodPost, "templates/welcome/publish", nil, ""); resp.StatusCode != http.StatusOK {
		t.Fatalf("publish by alias: %d", resp.StatusCode)
	}
	_, got = do(t, s, http.MethodGet, "templates/"+id, nil, "")
	if got["status"] != "published" || got["published_at"] == nil || got["has_unpublished_versions"] != false || got["current_version_id"] == draftVersion {
		t.Errorf("published template = %v, want published with a new version", got)
	}

	do(t, s, http.MethodPatch, "templates/"+id, nil, `{"subject":"Hi"}`)
	_, got = do(t, s, http.MethodGet, "templates/"+id, nil, "")
	if got["status"] != "published" || got["has_unpublished_versions"] != true || got["subject"] != "Hi" {
		t.Errorf("edited template = %v, want published with unpublished versions", got)
	}
}

func TestTemplates_TextRegeneratedUnlessGiven(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"n","html":"<p>One</p>"}`)
	do(t, s, http.MethodPatch, "templates/"+id, nil, `{"html":"<p>Two</p>"}`)
	if _, got := do(t, s, http.MethodGet, "templates/"+id, nil, ""); got["text"] != "Two" {
		t.Errorf("text = %v, want regenerated", got["text"])
	}
	do(t, s, http.MethodPatch, "templates/"+id, nil, `{"html":"<p>Three</p>","text":"custom"}`)
	if _, got := do(t, s, http.MethodGet, "templates/"+id, nil, ""); got["text"] != "custom" {
		t.Errorf("text = %v, want the given text", got["text"])
	}
	id2 := newTemplate(t, s, `{"name":"n2","html":"<p>x</p>","text":""}`)
	if _, got := do(t, s, http.MethodGet, "templates/"+id2, nil, ""); got["text"] != "" {
		t.Errorf("text = %v, want the explicit empty text", got["text"])
	}
}

func TestTemplates_ValidationAndAliases(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	for _, body := range []string{`{}`, `{"name":"n"}`, `{"html":"x"}`,
		`{"name":"n","html":"x","variables":[{"key":"A","type":"date"}]}`,
		`{"name":"n","html":"x","variables":[{"type":"string"}]}`,
		`{"name":"n","html":"x","variables":[{"key":"A","type":"string"},{"key":"A","type":"string"}]}`,
		`{"name":"n","html":"x","reply_to":5}`} {
		if resp, got := do(t, s, http.MethodPost, "templates", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	newTemplate(t, s, `{"name":"a","alias":"same","html":"x"}`)
	if resp, _ := do(t, s, http.MethodPost, "templates", nil, `{"name":"b","alias":"same","html":"x"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate alias on create: %d, want 409", resp.StatusCode)
	}
	other := newTemplate(t, s, `{"name":"c","html":"x"}`)
	if resp, _ := do(t, s, http.MethodPatch, "templates/"+other, nil, `{"alias":"same"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate alias on update: %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "templates/missing", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("missing template: %d, want 404", resp.StatusCode)
	}
}

func TestTemplates_VariableFallbacksKeepTheirJSONShape(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"n","html":"x","variables":[
		{"key":"N","type":"number","fallback_value":42},
		{"key":"B","type":"boolean","fallback_value":false},
		{"key":"O","type":"object","fallback_value":{"a":[1,"b"]}},
		{"key":"S","type":"string"}]}`)
	_, got := do(t, s, http.MethodGet, "templates/"+id, nil, "")
	vars := got["variables"].([]any)
	if len(vars) != 4 {
		t.Fatalf("variables = %v", vars)
	}
	if v := vars[0].(map[string]any); v["fallback_value"] != float64(42) || v["id"] == "" || v["created_at"] == "" {
		t.Errorf("number variable = %v", v)
	}
	if v := vars[1].(map[string]any); v["fallback_value"] != false {
		t.Errorf("boolean variable = %v", v)
	}
	if v := vars[3].(map[string]any); v["fallback_value"] != nil {
		t.Errorf("variable without a fallback = %v, want null", v)
	}
}

func TestTemplates_DuplicateAndList(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"Orig","alias":"orig","html":"<p>x</p>","variables":[{"key":"A","type":"string"}]}`)
	do(t, s, http.MethodPost, "templates/"+id+"/publish", nil, "")
	resp, dup := do(t, s, http.MethodPost, "templates/orig/duplicate", nil, "")
	if resp.StatusCode != http.StatusOK || dup["id"] == id {
		t.Fatalf("duplicate: %d %v", resp.StatusCode, dup)
	}
	_, got := do(t, s, http.MethodGet, "templates/"+dup["id"].(string), nil, "")
	if got["status"] != "draft" || got["alias"] != nil || got["name"] != "Orig (Copy)" || len(got["variables"].([]any)) != 1 {
		t.Errorf("duplicate = %v, want an unpublished copy without an alias", got)
	}
	_, page := do(t, s, http.MethodGet, "templates", nil, "")
	items := page["data"].([]any)
	if len(items) != 2 {
		t.Fatalf("list = %v", page)
	}
	if _, ok := items[0].(map[string]any)["html"]; ok {
		t.Errorf("list item carries html: %v", items[0])
	}
	if resp, _ := do(t, s, http.MethodDelete, "templates/orig", nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("delete by alias: %d", resp.StatusCode)
	}
}

func TestServerPatch(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"n","html":"x"}`)
	do(t, s, http.MethodPost, "templates/"+id+"/publish", nil, "")
	if !s.Patch(TemplatesCollection, id, map[string]any{"has_unpublished_versions": true}) {
		t.Fatal("Patch reports the template missing")
	}
	if _, got := do(t, s, http.MethodGet, "templates/"+id, nil, ""); got["has_unpublished_versions"] != true || got["status"] != "published" {
		t.Errorf("patched template = %v, want only the flag changed", got)
	}
	if s.Patch(TemplatesCollection, "nope", nil) {
		t.Error("Patch of a missing object reports success")
	}
}

func TestTemplates_NullClearsFields(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	id := newTemplate(t, s, `{"name":"n","alias":"a","from":"f@example.com","subject":"s","reply_to":["r@example.com"],"html":"<p>x</p>","text":"custom","variables":[{"key":"A","type":"string"}]}`)
	do(t, s, http.MethodPatch, "templates/"+id, nil, `{"name":"n","html":"<p>x</p>","alias":null,"from":null,"subject":null,"reply_to":null,"variables":null,"text":null}`)
	_, got := do(t, s, http.MethodGet, "templates/"+id, nil, "")
	for _, k := range []string{"alias", "from", "subject", "reply_to"} {
		if got[k] != nil {
			t.Errorf("%s = %v, want null", k, got[k])
		}
	}
	if v, _ := got["variables"].([]any); len(v) != 0 {
		t.Errorf("variables = %v, want none", got["variables"])
	}
	if got["text"] != "x" {
		t.Errorf("text = %v, want it generated again", got["text"])
	}
	// Absent fields are left alone.
	do(t, s, http.MethodPatch, "templates/"+id, nil, `{"subject":"again"}`)
	if _, got := do(t, s, http.MethodGet, "templates/"+id, nil, ""); got["subject"] != "again" {
		t.Errorf("subject = %v", got["subject"])
	}
	if resp, _ := do(t, s, http.MethodPatch, "templates/"+id, nil, `{"name":null}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("null name: %d, want 422", resp.StatusCode)
	}
}
