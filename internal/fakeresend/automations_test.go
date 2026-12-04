package fakeresend

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
)

const testSteps = `[{"key":"t","type":"trigger","config":{"event_name":"user.created"}},{"key":"d","type":"contact_delete"}]`

func TestAutomations_DefaultsAndUpdateRules(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)

	for name, body := range map[string]string{
		"unknown step type":  `{"name":"A","steps":[{"key":"t","type":"bogus","config":{}}],"connections":[]}`,
		"no steps":           `{"name":"A","steps":[],"connections":[]}`,
		"dangling edge":      `{"name":"A","steps":[{"key":"t","type":"trigger","config":{}}],"connections":[{"from":"t","to":"x"}]}`,
		"missing connection": `{"name":"A","steps":[{"key":"t","type":"trigger","config":{}}]}`,
	} {
		if resp, _ := do(t, s, http.MethodPost, "automations", nil, body); resp.StatusCode != http.StatusUnprocessableEntity {
			t.Errorf("%s: %d, want 422", name, resp.StatusCode)
		}
	}

	_, created := do(t, s, http.MethodPost, "automations", nil,
		`{"name":"A","steps":`+testSteps+`,"connections":[{"from":"t","to":"d"}]}`)
	path := "automations/" + created["id"].(string)
	_, got := do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "disabled" {
		t.Errorf("status = %v, want disabled by default", got["status"])
	}
	// A connection without a type reads back as default; a step without a
	// config reads back with an empty one.
	if b, _ := json.Marshal(got["connections"]); string(b) != `[{"from":"t","to":"d","type":"default"}]` {
		t.Errorf("connections = %s", b)
	}
	if b, _ := json.Marshal(got["steps"].([]any)[1]); string(b) != `{"config":{},"key":"d","type":"contact_delete"}` {
		t.Errorf("step = %s", b)
	}

	if resp, _ := do(t, s, http.MethodPatch, path, nil, `{"steps":`+testSteps+`}`); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("steps without connections: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodPatch, path, nil, `{"status":"enabled"}`)
	_, got = do(t, s, http.MethodGet, path, nil, "")
	if got["status"] != "enabled" || len(got["steps"].([]any)) != 2 {
		t.Errorf("after enabling = %v, want enabled with the steps kept", got)
	}

	_, stopped := do(t, s, http.MethodPost, path+"/stop", nil, "")
	if stopped["status"] != "disabled" {
		t.Errorf("stop = %v", stopped)
	}
	_, dup := do(t, s, http.MethodPost, path+"/duplicate", nil, "")
	_, copied := do(t, s, http.MethodGet, "automations/"+dup["id"].(string), nil, "")
	if copied["name"] != "A (copy)" || copied["status"] != "disabled" {
		t.Errorf("copy = %v", copied)
	}

	_, list := do(t, s, http.MethodGet, "automations?status=enabled", nil, "")
	if n := len(list["data"].([]any)); n != 0 {
		t.Errorf("%d enabled automations, want 0", n)
	}
}

func TestAutomations_Runs(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, created := do(t, s, http.MethodPost, "automations", nil,
		`{"name":"A","steps":`+testSteps+`,"connections":[]}`)
	id := created["id"].(string)
	s.AddAutomationRun(id, "completed")
	s.AddAutomationRun(id, "failed")
	s.AddAutomationRun(id, "running")

	_, all := do(t, s, http.MethodGet, "automations/"+id+"/runs", nil, "")
	if n := len(all["data"].([]any)); n != 3 {
		t.Errorf("%d runs, want 3", n)
	}
	_, some := do(t, s, http.MethodGet, "automations/"+id+"/runs?status=completed,failed", nil, "")
	if n := len(some["data"].([]any)); n != 2 {
		t.Errorf("%d completed or failed runs, want 2", n)
	}
	if resp, _ := do(t, s, http.MethodGet, "automations/"+id+"/runs?status=bogus", nil, ""); resp.StatusCode != http.StatusUnprocessableEntity {
		t.Errorf("bad status: %d, want 422", resp.StatusCode)
	}
	do(t, s, http.MethodDelete, "automations/"+id, nil, "")
	if n := len(s.Collection(AutomationRunsCollection).List()); n != 0 {
		t.Errorf("%d runs left after deleting the automation, want 0", n)
	}
}

func TestAutomations_CancelRun(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	_, a := do(t, s, http.MethodPost, "automations", nil, `{"name":"A","steps":`+testSteps+`,"connections":[]}`)
	_, b := do(t, s, http.MethodPost, "automations", nil, `{"name":"B","steps":`+testSteps+`,"connections":[]}`)
	id := a["id"].(string)
	running := s.AddAutomationRun(id, "running")
	quota := s.AddAutomationRun(id, "quota_exceeded")
	completed := s.AddAutomationRun(id, "completed")
	cancel := func(automation, run string) (int, map[string]any) {
		resp, got := do(t, s, http.MethodPost, "automations/"+automation+"/runs/"+run+"/cancel", nil, "")
		return resp.StatusCode, got
	}

	for _, run := range []string{running, quota, running} {
		if code, got := cancel(id, run); code != http.StatusOK || got["status"] != "cancelled" || got["id"] != run || got["object"] != "automation_run" {
			t.Errorf("cancel %s: %d %v, want 200 cancelled", run, code, got)
		}
	}
	if r, _ := s.Collection(AutomationRunsCollection).Get(running); r["status"] != "cancelled" || r["completed_at"] == nil {
		t.Errorf("run after cancel = %v, want cancelled with completed_at", r)
	}
	if code, _ := cancel(id, completed); code != http.StatusUnprocessableEntity {
		t.Errorf("cancel completed: %d, want 422", code)
	}
	if code, _ := cancel(b["id"].(string), running); code != http.StatusNotFound {
		t.Errorf("cancel through another automation: %d, want 404", code)
	}
	if code, _ := cancel("nope", running); code != http.StatusNotFound {
		t.Errorf("cancel for unknown automation: %d, want 404", code)
	}
}

func TestAutomations_ConfigDefault(t *testing.T) {
	s := New()
	t.Cleanup(s.Close)
	s.SetAutomationConfigDefault("retries", 3)
	_, created := do(t, s, http.MethodPost, "automations", nil, `{"name":"A","steps":`+testSteps+`,"connections":[]}`)
	_, got := do(t, s, http.MethodGet, "automations/"+created["id"].(string), nil, "")
	if b, _ := json.Marshal(got["steps"]); string(b) != `[{"config":{"event_name":"user.created","retries":3},"key":"t","type":"trigger"},`+
		`{"config":{"retries":3},"key":"d","type":"contact_delete"}]` {
		t.Errorf("steps = %s, want the default filled in", b)
	}
	s.SetAutomationConfigDefault("retries", nil)
	_, created = do(t, s, http.MethodPost, "automations", nil, `{"name":"B","steps":`+testSteps+`,"connections":[]}`)
	_, got = do(t, s, http.MethodGet, "automations/"+created["id"].(string), nil, "")
	if b, _ := json.Marshal(got["steps"]); strings.Contains(string(b), "retries") {
		t.Errorf("steps = %s, want no default after clearing it", b)
	}
}
