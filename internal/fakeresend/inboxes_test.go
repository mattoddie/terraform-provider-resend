package fakeresend

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// newInboxServer is a fake with a domain, example.com, to put inboxes on.
func newInboxServer(t *testing.T) *Server {
	t.Helper()
	s := New()
	t.Cleanup(s.Close)
	s.Collection(DomainsCollection).Create(map[string]any{"name": "example.com"})
	return s
}

func mustInbox(t *testing.T, s *Server, body string) string {
	t.Helper()
	resp, got := do(t, s, http.MethodPost, "inboxes", nil, body)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("create %s: %d %v", body, resp.StatusCode, got)
	}
	return got["id"].(string)
}

func TestInboxes_CreateValidationAndDefaults(t *testing.T) {
	s := newInboxServer(t)

	for _, body := range []string{
		`{}`, `{"email_address":"nope"}`, `{"email_address":"a@"}`,
		`{"email_address":"a@other.test"}`,
		`{"email_address":"a@example.com","name":""}`,
		`{"email_address":"a@example.com","name":"` + strings.Repeat("a", 65) + `"}`,
		`{"email_address":"a@example.com","from_name":"` + strings.Repeat("a", 79) + `"}`,
		`{"email_address":"a@example.com","from_name":"A <a@example.com>"}`,
		`{"email_address":"a@example.com","forwarding":"yes"}`,
	} {
		if resp, got := do(t, s, http.MethodPost, "inboxes", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create %.70s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}

	_, created := do(t, s, http.MethodPost, "inboxes", nil, `{"email_address":"  Help@Example.COM "}`)
	if len(created) != 2 || created["id"] == nil {
		t.Errorf("create response = %v, want only object and id", created)
	}
	_, got := do(t, s, http.MethodGet, "inboxes/"+created["id"].(string), nil, "")
	if got["email_address"] != "help@example.com" || got["name"] != "help@example.com" ||
		got["from_name"] != nil || got["receiving_address"] != nil || got["domain_id"] == nil {
		t.Errorf("GET = %v, want a lower-cased address as the default name and no forwarding", got)
	}
	if _, has := got["forwarding"]; has {
		t.Errorf("GET carries forwarding: %v", got)
	}
	if _, has := got["agent"]; has {
		t.Errorf("GET leaks the agent: %v", got)
	}
	if resp, _ := do(t, s, http.MethodPost, "inboxes", nil, `{"email_address":"HELP@example.com"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate address: %d, want 409", resp.StatusCode)
	}

	id := mustInbox(t, s, `{"email_address":"fwd@example.com","name":" Fwd ","from_name":"Team","forwarding":true}`)
	_, fwd := do(t, s, http.MethodGet, "inboxes/"+id, nil, "")
	if fwd["receiving_address"] == nil || fwd["name"] != "Fwd" || fwd["from_name"] != "Team" {
		t.Errorf("forwarding inbox = %v, want a receiving address, trimmed name and from_name", fwd)
	}
}

func TestInboxes_GetByIDOrAddressAndList(t *testing.T) {
	s := newInboxServer(t)
	id := mustInbox(t, s, `{"email_address":"a@example.com"}`)
	mustInbox(t, s, `{"email_address":"b@example.com"}`)

	_, got := do(t, s, http.MethodGet, "inboxes/"+url.PathEscape("A@Example.com"), nil, "")
	if got["id"] != id {
		t.Errorf("GET by mixed-case address = %v, want id %v", got, id)
	}
	if resp, _ := do(t, s, http.MethodGet, "inboxes/missing@example.com", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET unknown: %d, want 404", resp.StatusCode)
	}
	_, list := do(t, s, http.MethodGet, "inboxes", nil, "")
	items := list["data"].([]any)
	if len(items) != 2 || items[0].(map[string]any)["email_address"] != "b@example.com" {
		t.Errorf("list = %v, want two inboxes, newest first", items)
	}
	item := items[0].(map[string]any)
	for _, k := range []string{"receiving_address", "domain_id", "drafts"} {
		if _, has := item[k]; has {
			t.Errorf("list item carries %s: %v", k, item)
		}
	}
}

func TestInboxes_PatchNameAndFromName(t *testing.T) {
	s := newInboxServer(t)
	id := mustInbox(t, s, `{"email_address":"a@example.com","from_name":"Team"}`)

	for _, body := range []string{`{}`, `{"name":""}`, `{"name":null}`, `{"from_name":"<x>"}`} {
		if resp, got := do(t, s, http.MethodPatch, "inboxes/"+id, nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("patch %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	_, patched := do(t, s, http.MethodPatch, "inboxes/"+id, nil, `{"name":"  New  "}`)
	if len(patched) != 2 {
		t.Errorf("patch response = %v, want object and id", patched)
	}
	_, got := do(t, s, http.MethodGet, "inboxes/"+id, nil, "")
	if got["name"] != "New" || got["from_name"] != "Team" {
		t.Errorf("after renaming = %v, want name New and from_name kept", got)
	}
	for _, body := range []string{`{"from_name":""}`, `{"from_name":null}`} {
		do(t, s, http.MethodPatch, "inboxes/"+id, nil, `{"from_name":"Again"}`)
		do(t, s, http.MethodPatch, "inboxes/"+id, nil, body)
		if _, got := do(t, s, http.MethodGet, "inboxes/"+id, nil, ""); got["from_name"] != nil {
			t.Errorf("after %s from_name = %v, want null", body, got["from_name"])
		}
	}
	if resp, _ := do(t, s, http.MethodPatch, "inboxes/nope", nil, `{"name":"x"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("patch unknown: %d, want 404", resp.StatusCode)
	}
}

func TestInboxes_LabelsUniqueNamesColorsAndCascade(t *testing.T) {
	s := newInboxServer(t)
	id := mustInbox(t, s, `{"email_address":"a@example.com"}`)
	other := mustInbox(t, s, `{"email_address":"b@example.com"}`)

	for _, body := range []string{`{}`, `{"name":""}`, `{"name":"x","color":"red"}`, `{"name":"x","color":"#12345"}`} {
		if resp, got := do(t, s, http.MethodPost, "inboxes/"+id+"/labels", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create label %s: %d %v, want 422", body, resp.StatusCode, got)
		}
	}
	_, created := do(t, s, http.MethodPost, "inboxes/"+id+"/labels", nil, `{"name":" Urgent ","color":"#abcdef"}`)
	if len(created) != 2 || created["id"] == nil {
		t.Errorf("create response = %v, want object and id", created)
	}
	if resp, _ := do(t, s, http.MethodPost, "inboxes/"+id+"/labels", nil, `{"name":"URGENT"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("same name without case: %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "inboxes/"+other+"/labels", nil, `{"name":"urgent"}`); resp.StatusCode != http.StatusOK {
		t.Errorf("same name on another inbox: %d, want 200", resp.StatusCode)
	}
	_, random := do(t, s, http.MethodPost, "inboxes/"+id+"/labels", nil, `{"name":"Random"}`)

	_, list := do(t, s, http.MethodGet, "inboxes/"+id+"/labels", nil, "")
	items := list["data"].([]any)
	if len(items) != 2 || list["has_more"] != nil {
		t.Fatalf("labels = %v, want 2 and no pagination", list)
	}
	first := items[0].(map[string]any)
	if first["name"] != "Urgent" || first["color"] != "#ABCDEF" || first["created_at"] == nil {
		t.Errorf("first label = %v, want trimmed name and upper-case color", first)
	}
	if c, _ := items[1].(map[string]any)["color"].(string); !labelColorRe.MatchString(c) {
		t.Errorf("default color = %q, want #RRGGBB", c)
	}

	rid := random["id"].(string)
	if resp, _ := do(t, s, http.MethodPatch, "inboxes/"+id+"/labels/"+rid, nil, `{"name":"urgent"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("rename to a taken name: %d, want 409", resp.StatusCode)
	}
	do(t, s, http.MethodPatch, "inboxes/"+id+"/labels/"+rid, nil, `{"name":"Renamed","color":"#00ff00"}`)
	_, list = do(t, s, http.MethodGet, "inboxes/"+id+"/labels", nil, "")
	if got := list["data"].([]any)[1].(map[string]any); got["name"] != "Renamed" || got["color"] != "#00FF00" {
		t.Errorf("after PATCH = %v", got)
	}
	if resp, _ := do(t, s, http.MethodPatch, "inboxes/"+other+"/labels/"+rid, nil, `{"name":"x"}`); resp.StatusCode != http.StatusNotFound {
		t.Errorf("patch a label through another inbox: %d, want 404", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodDelete, "inboxes/"+id+"/labels/"+rid, nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("delete label: %d", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodDelete, "inboxes/"+id+"/labels/"+rid, nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("delete again: %d, want 404", resp.StatusCode)
	}

	do(t, s, http.MethodDelete, "inboxes/"+id, nil, "")
	if resp, _ := do(t, s, http.MethodGet, "inboxes/"+id+"/labels", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("labels of a deleted inbox: %d, want 404", resp.StatusCode)
	}
	if n := len(s.Collection(InboxLabelsCollection).List()); n != 1 {
		t.Errorf("%d labels left, want only the other inbox's", n)
	}
}

func TestInboxes_AgentPatchSemantics(t *testing.T) {
	s := newInboxServer(t)
	id := mustInbox(t, s, `{"email_address":"a@example.com"}`)
	path := "inboxes/" + id + "/agent"

	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["instructions"] != nil || got["tone"] != nil || len(got["actions"].([]any)) != 0 {
		t.Errorf("new agent = %v, want null, null and []", got)
	}
	for _, body := range []string{
		`{}`, `{"instructions":""}`, `{"instructions":"   "}`, `{"instructions":"` + strings.Repeat("a", 4001) + `"}`,
		`{"tone":"rude"}`, `{"actions":["fly"]}`, `{"actions":null}`,
	} {
		if resp, out := do(t, s, http.MethodPatch, path, nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("patch %.60s: %d %v, want 422", body, resp.StatusCode, out)
		}
	}
	do(t, s, http.MethodPatch, path, nil, `{"instructions":"  Be kind.\n","tone":"concise_casual","actions":["archive","draft_reply","archive"]}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	acts := got["actions"].([]any)
	if got["instructions"] != "Be kind." || got["tone"] != "concise_casual" || len(acts) != 2 || acts[0] != "archive" {
		t.Errorf("agent = %v, want trimmed instructions and deduplicated actions", got)
	}
	// Omitted fields keep their value; null clears; [] disables every action.
	do(t, s, http.MethodPatch, path, nil, `{"tone":null}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["tone"] != nil || got["instructions"] != "Be kind." || len(got["actions"].([]any)) != 2 {
		t.Errorf("after clearing the tone = %v, want only the tone cleared", got)
	}
	do(t, s, http.MethodPatch, path, nil, `{"actions":[]}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if len(got["actions"].([]any)) != 0 || got["instructions"] != "Be kind." {
		t.Errorf("after disabling the actions = %v", got)
	}
	if resp, _ := do(t, s, http.MethodGet, "inboxes/nope/agent", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("agent of an unknown inbox: %d, want 404", resp.StatusCode)
	}
}
