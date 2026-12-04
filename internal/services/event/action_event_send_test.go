package event_test

import (
	"encoding/json"
	"fmt"
	"regexp"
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
