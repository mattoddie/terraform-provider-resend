package event_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func actionCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps:                    steps,
	})
}

// sendConfig is the event "test" and a resend_event_send action for it with
// the given body, triggered once.
func sendConfig(name, body string) string {
	return eventConfig(name, "") + trigger("send", "action.resend_event_send.test") + fmt.Sprintf(`
action "resend_event_send" "test" {
  config {
    event = resend_event.test.name
%s
  }
}
`, body)
}

// TestAccEventSendAction_basic sends an event with a nested payload and
// checks the request the fake received: the payload keeps its JSON types.
func TestAccEventSendAction_basic(t *testing.T) {
	acctest.SkipIfReal(t, "needs a contact and inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config: sendConfig(name, `    email   = "Someone@Example.com"
    payload = { plan = "pro", seats = 3, big = 12345678901234567890, ratio = 0.5, trial = true, tags = ["a", "b"], owner = { name = "Ann" } }`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					var sent []byte
					for _, r := range acctest.Fake().Requests() {
						if r.Method == "POST" && r.Path == "/events/send" {
							sent = r.Body
						}
					}
					var body struct {
						Event     string          `json:"event"`
						Email     string          `json:"email"`
						ContactID *string         `json:"contact_id"`
						Payload   json.RawMessage `json:"payload"`
					}
					if err := json.Unmarshal(sent, &body); err != nil {
						return fmt.Errorf("send request %q: %v", sent, err)
					}
					const want = `{"big":12345678901234567890,"owner":{"name":"Ann"},"plan":"pro","ratio":0.5,"seats":3,"tags":["a","b"],"trial":true}`
					if body.Event != name || body.Email != "Someone@Example.com" || body.ContactID != nil || string(body.Payload) != want {
						return fmt.Errorf("send request = %s, want event %s for the email with payload %s", sent, name, want)
					}
					if n := len(acctest.Fake().Collection(fakeresend.EventSendsCollection).List()); n < 1 {
						return fmt.Errorf("no event recorded as sent")
					}
					return nil
				}),
			},
		},
	)
}

// TestAccEventSendAction_contactID sends an event by contact ID without a
// payload.
func TestAccEventSendAction_contactID(t *testing.T) {
	acctest.SkipIfReal(t, "needs a contact and inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config:    sendConfig(name, `    contact_id = "d91cd9bd-1176-453e-8fc1-35364d380206"`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					for _, r := range acctest.Fake().Requests() {
						if r.Method == "POST" && r.Path == "/events/send" {
							if want := `{"event":"` + name + `","contact_id":"d91cd9bd-1176-453e-8fc1-35364d380206"}`; string(r.Body) != want+"\n" && string(r.Body) != want {
								return fmt.Errorf("send request = %s, want %s", r.Body, want)
							}
							return nil
						}
					}
					return fmt.Errorf("no send request")
				}),
			},
		},
	)
}

// sendRequests returns the POST /events/send requests the fake recorded.
func sendRequests() []fakeresend.RecordedRequest {
	var out []fakeresend.RecordedRequest
	for _, r := range acctest.Fake().Requests() {
		if r.Method == "POST" && r.Path == "/events/send" {
			out = append(out, r)
		}
	}
	return out
}

// uuidKey matches the default Idempotency-Key, a random version 4 UUID.
var uuidKey = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// countSends returns how many events the fake sent with the given name for
// the given email.
func countSends(name, email string) int {
	n := 0
	for _, s := range acctest.Fake().Collection(fakeresend.EventSendsCollection).List() {
		if s["event"] == name && s["email"] == email {
			n++
		}
	}
	return n
}

// TestAccEventSendAction_idempotencyKey checks the default key, a random
// UUID, and an explicit one.
func TestAccEventSendAction_idempotencyKey(t *testing.T) {
	acctest.SkipIfReal(t, "inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config:    sendConfig(name, `    email   = "default-key@example.com"`+"\n"+`    payload = { plan = "pro" }`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := sendRequests()
					if len(reqs) != 1 {
						return fmt.Errorf("got %d POST /events/send, want 1", len(reqs))
					}
					if got := reqs[0].Header.Get("Idempotency-Key"); !uuidKey.MatchString(got) {
						return fmt.Errorf("Idempotency-Key = %q, want a random UUID", got)
					}
					return nil
				}),
			},
		},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config: strings.Replace(sendConfig(name, `    email           = "explicit-key@example.com"
    idempotency_key = "order/123"`), `"send"`, `"send_explicit"`, 1),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := sendRequests()
					if len(reqs) != 1 {
						return fmt.Errorf("got %d POST /events/send, want 1", len(reqs))
					}
					if got := reqs[0].Header.Get("Idempotency-Key"); got != "order/123" {
						return fmt.Errorf("Idempotency-Key = %q, want the explicit key", got)
					}
					return nil
				}),
			},
		},
	)
}

// twiceConfig is the event "test" and a resend_event_send action for it
// with the given body, triggered by two resources in one apply.
func twiceConfig(name, body string) string {
	return eventConfig(name, "") + trigger("first", "action.resend_event_send.test") +
		trigger("second", "action.resend_event_send.test") + fmt.Sprintf(`
action "resend_event_send" "test" {
  config {
    event = resend_event.test.name
%s
  }
}
`, body)
}

// TestAccEventSendAction_reinvokeSendsAgain invokes the same send twice
// without a key: each invocation gets its own key, so the event is sent
// twice, as in v0.2.0.
func TestAccEventSendAction_reinvokeSendsAgain(t *testing.T) {
	acctest.SkipIfReal(t, "inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config:    twiceConfig(name, `    email = "twice@example.com"`),
		},
		// Checked in a later step: Terraform may run the actions after the
		// step's state checks read the fake.
		resource.TestStep{
			Config: twiceConfig(name, `    email = "twice@example.com"`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := sendRequests()
					if len(reqs) != 2 {
						return fmt.Errorf("got %d POST /events/send, want 2", len(reqs))
					}
					a, b := reqs[0].Header.Get("Idempotency-Key"), reqs[1].Header.Get("Idempotency-Key")
					if !uuidKey.MatchString(a) || !uuidKey.MatchString(b) || a == b {
						return fmt.Errorf("keys %q and %q, want two different random keys", a, b)
					}
					if n := countSends(name, "twice@example.com"); n != 2 {
						return fmt.Errorf("event sent %d times, want 2", n)
					}
					return nil
				}),
			},
		},
	)
}

// TestAccEventSendAction_explicitKeyReplayed invokes a send with an
// explicit key twice: the fake, like Resend, replays the second and sends
// the event once.
func TestAccEventSendAction_explicitKeyReplayed(t *testing.T) {
	acctest.SkipIfReal(t, "inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	body := `    email           = "once@example.com"
    idempotency_key = "signup/once"`
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() { acctest.Fake().ResetRequests() },
			Config:    twiceConfig(name, body),
		},
		resource.TestStep{
			Config: twiceConfig(name, body),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := sendRequests()
					if len(reqs) != 2 {
						return fmt.Errorf("got %d POST /events/send, want 2", len(reqs))
					}
					for _, r := range reqs {
						if got := r.Header.Get("Idempotency-Key"); got != "signup/once" {
							return fmt.Errorf("Idempotency-Key = %q, want the explicit key", got)
						}
					}
					if n := countSends(name, "once@example.com"); n != 1 {
						return fmt.Errorf("event sent %d times, want 1", n)
					}
					return nil
				}),
			},
		},
	)
}

// TestAccEventSendAction_retryReusesKey fails the first send with a 500:
// the provider retries with the same default key, and the event is sent
// once.
func TestAccEventSendAction_retryReusesKey(t *testing.T) {
	acctest.SkipIfReal(t, "injects a server error")
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{Config: eventConfig(name, "")},
		resource.TestStep{
			PreConfig: func() {
				acctest.Fake().ResetRequests()
				acctest.Fake().FailNext(http.MethodPost, "/events/send", http.StatusInternalServerError, nil,
					`{"statusCode":500,"name":"internal_server_error","message":"Try again."}`)
			},
			Config: sendConfig(name, `    email = "retry@example.com"`),
		},
		resource.TestStep{
			Config: sendConfig(name, `    email = "retry@example.com"`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := sendRequests()
					if len(reqs) != 2 {
						return fmt.Errorf("got %d POST /events/send, want the failed one and its retry", len(reqs))
					}
					a, b := reqs[0].Header.Get("Idempotency-Key"), reqs[1].Header.Get("Idempotency-Key")
					if !uuidKey.MatchString(a) || a != b {
						return fmt.Errorf("keys %q and %q, want the same random key on the retry", a, b)
					}
					if n := countSends(name, "retry@example.com"); n != 1 {
						return fmt.Errorf("event sent %d times, want 1", n)
					}
					return nil
				}),
			},
		},
	)
}

func TestAccEventSendAction_idempotencyKeyLength(t *testing.T) {
	name := acctest.RandomName(t)
	actionCase(t, resource.TestStep{
		Config: sendConfig(name, `    email           = "someone@example.com"
    idempotency_key = "`+strings.Repeat("k", 257)+`"`),
		ExpectError: regexp.MustCompile(`(?s)idempotency_key.*between 1 and 256`),
	})
}

func TestAccEventSendAction_exactlyOneOf(t *testing.T) {
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{
			Config:      sendConfig(name, ""),
			ExpectError: regexp.MustCompile(`(?s)Missing Attribute Configuration.*Exactly one of these attributes must be\s+configured: \[contact_id,email\]`),
		},
		resource.TestStep{
			Config: sendConfig(name, `    contact_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
    email      = "someone@example.com"`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*\[contact_id,email\]`),
		},
	)
}

func TestAccEventSendAction_invalidPayload(t *testing.T) {
	name := acctest.RandomName(t)
	actionCase(t,
		resource.TestStep{
			Config: sendConfig(name, `    email   = "someone@example.com"
    payload = ["not", "an", "object"]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid payload.*must be an object`),
		},
	)
}

// TestAccEventSendAction_exactlyOneOfFromVariables checks contact_id and
// email are revalidated at invoke, since Terraform validates actions while
// variable values are unknown.
func TestAccEventSendAction_exactlyOneOfFromVariables(t *testing.T) {
	name := acctest.RandomName(t)
	vars := func(contactID, email string) string {
		return fmt.Sprintf(`
variable "contact_id" {
  type    = string
  default = %s
}

variable "email" {
  type    = string
  default = %s
}
`, contactID, email)
	}
	// Each case is its own test: a failed action leaves the trigger created,
	// so a later step would not invoke the action again.
	cases := map[string]struct{ config, want string }{
		"neither": {
			vars("null", "null") + sendConfig(name, `    email = var.email`),
			`(?s)Missing Attribute Configuration.*Exactly one of these attributes must be\s+configured: \[contact_id,email\]`,
		},
		"both": {
			vars(`"d91cd9bd-1176-453e-8fc1-35364d380206"`, `"someone@example.com"`) + sendConfig(name, `    contact_id = var.contact_id
    email      = var.email`),
			`(?s)Invalid Attribute Combination.*\[contact_id,email\]`,
		},
		"empty": {
			vars("null", `""`) + sendConfig(name, `    email = var.email`),
			`(?s)Invalid Attribute Value Length.*email`,
		},
	}
	for caseName, tc := range cases {
		t.Run(caseName, func(t *testing.T) {
			actionCase(t, resource.TestStep{Config: tc.config, ExpectError: regexp.MustCompile(tc.want)})
		})
	}
}
