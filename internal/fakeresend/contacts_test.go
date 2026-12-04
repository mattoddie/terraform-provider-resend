package fakeresend

import (
	"bytes"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func TestContacts_EmailLowerCasedUniqueAndAddressable(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, created := do(t, s, http.MethodPost, "contacts", nil, `{"email":"Ada@Example.COM","first_name":"Ada"}`)
	id := created["id"].(string)
	for _, key := range []string{id, "ada@example.com", "ADA@example.com"} {
		resp, got := do(t, s, http.MethodGet, "contacts/"+key, nil, "")
		if resp.StatusCode != http.StatusOK || got["email"] != "ada@example.com" || got["last_name"] != nil {
			t.Errorf("GET %s = %d %v", key, resp.StatusCode, got)
		}
	}
	if resp, _ := do(t, s, http.MethodPost, "contacts", nil, `{"email":"ada@EXAMPLE.com"}`); resp.StatusCode != http.StatusConflict {
		t.Errorf("duplicate email: %d, want 409", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodPost, "contacts", nil, `{"email":"nope"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("invalid email: %d, want 422", resp.StatusCode)
	}
}

func TestContacts_PropertiesTypedAndCleared(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"city","type":"string"}`)
	do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"age","type":"number"}`)

	for _, body := range []string{
		`{"email":"a@b.co","properties":{"unknown":"x"}}`,
		`{"email":"a@b.co","properties":{"age":"36"}}`,
		`{"email":"a@b.co","properties":{"city":1}}`,
	} {
		if resp, _ := do(t, s, http.MethodPost, "contacts", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", body, resp.StatusCode)
		}
	}
	_, created := do(t, s, http.MethodPost, "contacts", nil, `{"email":"a@b.co","properties":{"city":"London","age":36.5}}`)
	path := "contacts/" + created["id"].(string)
	_, got := do(t, s, http.MethodGet, path, nil, "")
	props := got["properties"].(map[string]any)
	if c := props["city"].(map[string]any); c["value"] != "London" || c["type"] != "string" {
		t.Errorf("city = %v", c)
	}
	if a := props["age"].(map[string]any); a["value"] != 36.5 || a["type"] != "number" {
		t.Errorf("age = %v", a)
	}

	// PATCH: null removes a property and clears a name; absent fields stay.
	do(t, s, http.MethodPatch, path, nil, `{"first_name":"Ada"}`)
	do(t, s, http.MethodPatch, path, nil, `{"last_name":"L","properties":{"city":null}}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	props = got["properties"].(map[string]any)
	if _, has := props["city"]; has || props["age"] == nil || got["first_name"] != "Ada" || got["last_name"] != "L" {
		t.Errorf("after PATCH = %v", got)
	}
	do(t, s, http.MethodPatch, path, nil, `{"first_name":null}`)
	if _, got = do(t, s, http.MethodGet, path, nil, ""); got["first_name"] != nil {
		t.Errorf("first_name = %v, want null", got["first_name"])
	}

	_, list := do(t, s, http.MethodGet, "contacts", nil, "")
	if item := list["data"].([]any)[0].(map[string]any); item["properties"] != nil {
		t.Errorf("list item = %v, want no properties", item)
	}
}

func TestContacts_SegmentsAndTopics(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, c := do(t, s, http.MethodPost, "contacts", nil, `{"email":"a@b.co"}`)
	_, seg := do(t, s, http.MethodPost, "segments", nil, `{"name":"S"}`)
	_, topic := do(t, s, http.MethodPost, "topics", nil, `{"name":"T","default_subscription":"opt_in"}`)
	cid, sid, tid := c["id"].(string), seg["id"].(string), topic["id"].(string)

	if resp, _ := do(t, s, http.MethodPost, "contacts/"+cid+"/segments/nope", nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("unknown segment: %d, want 404", resp.StatusCode)
	}
	do(t, s, http.MethodPost, "contacts/a@b.co/segments/"+sid, nil, "")
	_, list := do(t, s, http.MethodGet, "contacts/"+cid+"/segments", nil, "")
	if data := list["data"].([]any); len(data) != 1 || data[0].(map[string]any)["id"] != sid {
		t.Errorf("contact segments = %v", list)
	}
	_, members := do(t, s, http.MethodGet, "segments/"+sid+"/contacts", nil, "")
	if data := members["data"].([]any); len(data) != 1 || data[0].(map[string]any)["id"] != cid {
		t.Errorf("segment contacts = %v", members)
	}

	// The SDKs send the bare array; the documented {"topics": [...]} works too.
	do(t, s, http.MethodPatch, "contacts/"+cid+"/topics", nil, `[{"id":"`+tid+`","subscription":"opt_out"}]`)
	_, topics := do(t, s, http.MethodGet, "contacts/"+cid+"/topics", nil, "")
	if data := topics["data"].([]any); len(data) != 1 || data[0].(map[string]any)["subscription"] != "opt_out" {
		t.Errorf("contact topics = %v", topics)
	}
	do(t, s, http.MethodPatch, "contacts/"+cid+"/topics", nil, `{"topics":[{"id":"`+tid+`","subscription":"opt_in"}]}`)
	_, topics = do(t, s, http.MethodGet, "contacts/"+cid+"/topics", nil, "")
	if data := topics["data"].([]any); data[0].(map[string]any)["subscription"] != "opt_in" {
		t.Errorf("contact topics = %v", topics)
	}
	if resp, _ := do(t, s, http.MethodPatch, "contacts/"+cid+"/topics", nil, `[{"id":"`+tid+`","subscription":"maybe"}]`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("bad subscription: %d, want 422", resp.StatusCode)
	}

	// Deleting the contact removes its memberships.
	do(t, s, http.MethodDelete, "contacts/"+cid, nil, "")
	if n := len(s.Collection(ContactSegmentsCollection).List()) + len(s.Collection(ContactTopicsCollection).List()); n != 0 {
		t.Errorf("%d memberships left after deleting the contact", n)
	}
}

func TestContacts_ImportProgressesAndCounts(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	do(t, s, http.MethodPost, "contacts", nil, `{"email":"old@b.co","first_name":"Old"}`)
	_, seg := do(t, s, http.MethodPost, "segments", nil, `{"name":"S"}`)
	sid := seg["id"].(string)

	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	fw, _ := mw.CreateFormFile("file", "import.csv")
	_, _ = io.WriteString(fw, "Mail,Name\nNew@B.co,New\nold@b.co,Changed\nbad,X\n")
	_ = mw.WriteField("column_map", `{"email":"Mail","first_name":"Name"}`)
	_ = mw.WriteField("on_conflict", "upsert")
	_ = mw.WriteField("segments", `[{"id":"`+sid+`"}]`)
	_ = mw.Close()
	req, _ := http.NewRequest(http.MethodPost, s.URL()+"contacts/imports", &body)
	req.Header.Set("Authorization", "Bearer "+APIKey)
	req.Header.Set("User-Agent", "test")
	req.Header.Set("Content-Type", mw.FormDataContentType())
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	raw, _ := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), `"id"`) {
		t.Fatalf("import = %d %s", resp.StatusCode, raw)
	}
	id := strings.Split(strings.Split(string(raw), `"id":"`)[1], `"`)[0]

	var statuses []string
	var last map[string]any
	for i := range 3 {
		_, last = do(t, s, http.MethodGet, "contacts/imports/"+id, nil, "")
		statuses = append(statuses, last["status"].(string))
		if done := last["completed_at"] != nil; done != (i == 2) {
			t.Errorf("poll %d: completed_at = %v", i, last["completed_at"])
		}
		if i == 0 {
			// Listing shows the import as it stands, without advancing it.
			_, page := do(t, s, http.MethodGet, "contacts/imports?status=queued", nil, "")
			if data := page["data"].([]any); len(data) != 1 || data[0].(map[string]any)["id"] != id {
				t.Errorf("queued imports = %v", page)
			}
			_, page = do(t, s, http.MethodGet, "contacts/imports?status=completed", nil, "")
			if data := page["data"].([]any); len(data) != 0 {
				t.Errorf("completed imports = %v", page)
			}
		}
	}
	if strings.Join(statuses, ",") != "queued,in_progress,completed" {
		t.Errorf("statuses = %v", statuses)
	}
	if resp, _ := do(t, s, http.MethodGet, "contacts/imports?status=done", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("unknown status: %d, want 422", resp.StatusCode)
	}
	counts := last["counts"].(map[string]any)
	if counts["total"] != 3.0 || counts["created"] != 1.0 || counts["updated"] != 1.0 || counts["failed"] != 1.0 {
		t.Errorf("counts = %v", counts)
	}
	_, got := do(t, s, http.MethodGet, "contacts/new@b.co", nil, "")
	_, old := do(t, s, http.MethodGet, "contacts/old@b.co", nil, "")
	if got["first_name"] != "New" || old["first_name"] != "Changed" {
		t.Errorf("imported = %v, upserted = %v", got, old)
	}
	_, members := do(t, s, http.MethodGet, "segments/"+sid+"/contacts", nil, "")
	if n := len(members["data"].([]any)); n != 2 {
		t.Errorf("%d contacts in the segment, want 2", n)
	}
}

func TestContacts_PropertyFallbacksAndStalledImports(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"city","type":"string","fallback_value":"Nowhere"}`)
	do(t, s, http.MethodPost, "contact-properties", nil, `{"key":"age","type":"number"}`)
	_, created := do(t, s, http.MethodPost, "contacts", nil, `{"email":"a@b.co","properties":{"age":3}}`)
	path := "contacts/" + created["id"].(string)

	_, got := do(t, s, http.MethodGet, path, nil, "")
	if props := got["properties"].(map[string]any); len(props) != 1 {
		t.Errorf("properties = %v, want only age", props)
	}
	s.ReturnPropertyFallbacks(true)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	props := got["properties"].(map[string]any)
	if c := props["city"].(map[string]any); c["value"] != "Nowhere" || c["type"] != "string" {
		t.Errorf("city = %v, want the fallback", c)
	}
	if a := props["age"].(map[string]any); a["value"] != 3.0 {
		t.Errorf("age = %v, want the contact's value", a)
	}

	s.StallContactImports(true)
	id := s.Collection(ContactImportsCollection).Create(map[string]any{"status": "queued", "created_at": "now", "polls": 0})
	for range 4 {
		if _, imp := do(t, s, http.MethodGet, "contacts/imports/"+id, nil, ""); imp["status"] != "in_progress" {
			t.Fatalf("stalled import status = %v", imp["status"])
		}
	}
}

// TestContacts_EscapedEmailInPath checks that an email in the path is found
// after unescaping, with %2F inside one segment rather than splitting it.
func TestContacts_EscapedEmailInPath(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	email := "a%b?c#d+e/f@example.com"
	_, created := do(t, s, http.MethodPost, "contacts", nil, `{"email":"`+email+`"}`)
	id, _ := created["id"].(string)
	if id == "" {
		t.Fatalf("create = %v", created)
	}
	resp, got := do(t, s, http.MethodGet, "contacts/"+url.PathEscape(email), nil, "")
	if resp.StatusCode != http.StatusOK || got["id"] != id {
		t.Errorf("GET by escaped email: %d %v, want contact %s", resp.StatusCode, got, id)
	}
	if path := s.Requests()[len(s.Requests())-1].Path; path != "/contacts/"+email {
		t.Errorf("recorded path = %q, want the unescaped path", path)
	}
}
