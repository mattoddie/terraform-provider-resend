package resendx_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func TestUpdateEvent_SendsNullSchema(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"event","id":"e1"}`, &method, &path, &sent)
	if err := c.UpdateEvent(context.Background(), "e1", resendx.UpdateEventRequest{}); err != nil {
		t.Fatal(err)
	}
	if method != "PATCH" || path != "/events/e1" || sent != `{"schema":null}` {
		t.Errorf("request = %s %s %s, want PATCH /events/e1 with schema null", method, path, sent)
	}
	if err := c.UpdateEvent(context.Background(), "e1", resendx.UpdateEventRequest{Schema: map[string]string{"plan": "string"}}); err != nil {
		t.Fatal(err)
	}
	if sent != `{"schema":{"plan":"string"}}` {
		t.Errorf("body = %s", sent)
	}
}

func TestGetEvent_EscapesName(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"event","id":"e1","name":"a/b","schema":{"x":"number"},"created_at":"c"}`, &method, &path, &sent)
	e, err := c.GetEvent(context.Background(), "a/b")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/events/a%2Fb" || e.Id != "e1" || e.Schema["x"] != "number" {
		t.Errorf("GET %s, event = %+v", path, e)
	}
}

func TestAutomation_RawStepsRoundTrip(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"automation","id":"a1"}`, &method, &path, &sent)
	id, err := c.CreateAutomation(context.Background(), resendx.CreateAutomationRequest{
		Name:        "Flow",
		Status:      "disabled",
		Steps:       json.RawMessage(`[{"key":"t","type":"trigger","config":{"n":12345678901234567890}}]`),
		Connections: json.RawMessage(`[]`),
	})
	if err != nil || id != "a1" {
		t.Fatalf("id = %q, err = %v", id, err)
	}
	if want := `{"name":"Flow","status":"disabled","steps":[{"key":"t","type":"trigger","config":{"n":12345678901234567890}}],"connections":[]}`; sent != want {
		t.Errorf("body = %s, want %s", sent, want)
	}

	// An update of the status alone leaves out the rest.
	if err := c.UpdateAutomation(context.Background(), "a1", resendx.UpdateAutomationRequest{Status: "enabled"}); err != nil {
		t.Fatal(err)
	}
	if method != "PATCH" || path != "/automations/a1" || sent != `{"status":"enabled"}` {
		t.Errorf("request = %s %s %s", method, path, sent)
	}

	c = topicClient(t, `{"object":"automation","id":"a1","name":"Flow","status":"enabled","steps":[{"key":"t"}],"connections":[]}`, &method, &path, &sent)
	a, err := c.GetAutomation(context.Background(), "a1")
	if err != nil {
		t.Fatal(err)
	}
	if path != "/automations/a1" || a.Status != "enabled" || string(a.Steps) != `[{"key":"t"}]` || string(a.Connections) != `[]` {
		t.Errorf("GET %s, automation = %+v", path, a)
	}
}

func TestCancelAutomationRun_EscapesPath(t *testing.T) {
	var method, path, sent string
	c := topicClient(t, `{"object":"automation_run","id":"r/1","status":"cancelled"}`, &method, &path, &sent)
	status, err := c.CancelAutomationRun(context.Background(), "a 1", "r/1")
	if err != nil || status != "cancelled" {
		t.Fatalf("status = %q, err = %v", status, err)
	}
	if method != "POST" || path != "/automations/a%201/runs/r%2F1/cancel" || sent != "" {
		t.Errorf("request = %s %s body %q", method, path, sent)
	}
}
