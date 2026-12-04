package fakeresend

import (
	"net/http"
	"testing"
)

func TestBroadcasts_Lifecycle(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, seg := do(t, s, http.MethodPost, "segments", nil, `{"name":"S"}`)
	segID := seg["id"].(string)

	for body, why := range map[string]string{
		`{"from":"a@example.com","subject":"s"}`:                                                "no segment_id",
		`{"segment_id":"` + segID + `","subject":"s"}`:                                          "no from",
		`{"segment_id":"` + segID + `","from":"a@example.com"}`:                                 "no subject",
		`{"segment_id":"nope","from":"a@example.com","subject":"s"}`:                            "unknown segment",
		`{"segment_id":"` + segID + `","from":"a@example.com","subject":"s","topic_id":"nope"}`: "unknown topic",
	} {
		if resp, _ := do(t, s, http.MethodPost, "broadcasts", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("create with %s: %d, want 422", why, resp.StatusCode)
		}
	}

	_, created := do(t, s, http.MethodPost, "broadcasts", nil,
		`{"segment_id":"`+segID+`","from":"a@example.com","subject":"s","name":"B","reply_to":"r@example.com","html":"<p>x</p>"}`)
	if len(created) != 1 {
		t.Errorf("create response = %v, want only id", created)
	}
	path := "broadcasts/" + created["id"].(string)
	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "draft" || got["name"] != "B" || got["text"] != nil || got["topic_id"] != nil || got["sent_at"] != nil {
		t.Errorf("GET = %v", got)
	}
	if rt, _ := got["reply_to"].([]any); len(rt) != 1 || rt[0] != "r@example.com" {
		t.Errorf("reply_to = %v, want a list", got["reply_to"])
	}

	// null clears; absent fields stay; required fields cannot be cleared.
	do(t, s, http.MethodPatch, path, nil, `{"name":null,"reply_to":null,"html":"","subject":"t"}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["name"] != nil || got["reply_to"] != nil || got["html"] != nil || got["subject"] != "t" || got["from"] != "a@example.com" {
		t.Errorf("after PATCH = %v", got)
	}
	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"subject":null}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("PATCH subject null: %d, want 422", resp.StatusCode)
	}

	// Cancel needs a scheduled broadcast.
	if resp, _ := do(t, s, http.MethodPost, path+"/cancel", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("cancel a draft: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodPost, path+"/send", nil, `{"scheduled_at":"in 1 hour"}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "queued" || got["scheduled_at"] != "in 1 hour" {
		t.Errorf("scheduled = %v", got)
	}
	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"subject":"u"}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("PATCH a queued broadcast: %d, want 422", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodDelete, path, nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("DELETE a queued broadcast: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodPost, path+"/cancel", nil, "")
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "draft" || got["scheduled_at"] != nil {
		t.Errorf("canceled = %v", got)
	}

	do(t, s, http.MethodPost, path+"/send", nil, `{}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "sent" || got["sent_at"] == nil {
		t.Errorf("sent = %v", got)
	}
	if resp, _ := do(t, s, http.MethodPost, path+"/send", nil, `{}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("send twice: %d, want 422", resp.StatusCode)
	}

	// Duplicate makes a new draft of a sent broadcast; its name gets a suffix.
	_, named := do(t, s, http.MethodPost, "broadcasts", nil, `{"segment_id":"`+segID+`","from":"a@example.com","subject":"s","name":"N"}`)
	do(t, s, http.MethodPost, "broadcasts/"+named["id"].(string)+"/send", nil, "")
	_, dup := do(t, s, http.MethodPost, "broadcasts/"+named["id"].(string)+"/duplicate", nil, "")
	_, got = do(t, s, http.MethodGet, "broadcasts/"+dup["id"].(string), nil, "")
	if got["status"] != "draft" || got["name"] != "N (copy)" || got["sent_at"] != nil {
		t.Errorf("duplicate = %v", got)
	}

	// List items carry no content; a draft can be deleted.
	_, list := do(t, s, http.MethodGet, "broadcasts", nil, "")
	if item := list["data"].([]any)[0].(map[string]any); item["html"] != nil || item["status"] == nil {
		t.Errorf("list item = %v", item)
	}
	if resp, _ := do(t, s, http.MethodDelete, "broadcasts/"+dup["id"].(string), nil, ""); resp.StatusCode != http.StatusOK {
		t.Errorf("DELETE a draft: %d", resp.StatusCode)
	}
	if resp, _ := do(t, s, http.MethodGet, "broadcasts/"+dup["id"].(string), nil, ""); resp.StatusCode != http.StatusNotFound {
		t.Errorf("GET deleted: %d, want 404", resp.StatusCode)
	}
}

func TestBroadcasts_GenerateText(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	s.GenerateBroadcastText(true)
	_, seg := do(t, s, http.MethodPost, "segments", nil, `{"name":"S"}`)
	_, created := do(t, s, http.MethodPost, "broadcasts", nil,
		`{"segment_id":"`+seg["id"].(string)+`","from":"a@example.com","subject":"s","html":"<p>One</p>"}`)
	path := "broadcasts/" + created["id"].(string)
	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["text"] != "One" {
		t.Errorf("generated text = %v, want One", got["text"])
	}
	do(t, s, http.MethodPatch, path, nil, `{"html":"<p>Two</p>"}`)
	if _, got = do(t, s, http.MethodGet, path, nil, ""); got["text"] != "Two" {
		t.Errorf("text after html change = %v, want Two", got["text"])
	}
	do(t, s, http.MethodPatch, path, nil, `{"text":"Mine"}`)
	if _, got = do(t, s, http.MethodGet, path, nil, ""); got["text"] != "Mine" {
		t.Errorf("text = %v, want Mine", got["text"])
	}
	do(t, s, http.MethodPatch, path, nil, `{"subject":"t"}`)
	if _, got = do(t, s, http.MethodGet, path, nil, ""); got["text"] != "Mine" {
		t.Errorf("text kept = %v, want Mine", got["text"])
	}
	s.GenerateBroadcastText(false)
	_, plain := do(t, s, http.MethodPost, "broadcasts", nil,
		`{"segment_id":"`+seg["id"].(string)+`","from":"a@example.com","subject":"s","html":"<p>One</p>"}`)
	if _, got = do(t, s, http.MethodGet, "broadcasts/"+plain["id"].(string), nil, ""); got["text"] != nil {
		t.Errorf("text with generation off = %v, want null", got["text"])
	}
}
