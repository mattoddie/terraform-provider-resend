package email_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const fullSend = `    from     = "Acme <hello@example.com>"
    to       = ["Someone@Example.com"]
    subject  = "Welcome"
    html     = "<p>Hi & welcome</p>"
    text     = "Hi"
    cc       = ["cc@example.com"]
    bcc      = ["bcc@example.com"]
    reply_to = ["support@example.com"]
    headers  = { "X-Entity-Ref-ID" = "123" }
    tags     = [{ name = "category", value = "welcome" }]
    topic_id = "b6d24b8e-af0b-4c3c-be0c-359bbd97381e"`

// TestAccEmailSendAction_basic sends an email and checks the exact request:
// the body, and an Idempotency-Key that is the SHA-256 of that body.
func TestAccEmailSendAction_basic(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	actionCase(t,
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", fullSend),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := posts("POST", "/emails")
					if len(reqs) != 1 {
						return fmt.Errorf("got %d POST /emails, want 1", len(reqs))
					}
					// json.Marshal escapes <, > and &. The key is the SHA-256 of
					// the body less its trailing newline.
					const want = `{"bcc":["bcc@example.com"],"cc":["cc@example.com"],"from":"Acme \u003chello@example.com\u003e",` +
						`"headers":{"X-Entity-Ref-ID":"123"},"html":"\u003cp\u003eHi \u0026 welcome\u003c/p\u003e",` +
						`"reply_to":["support@example.com"],"subject":"Welcome","tags":[{"name":"category","value":"welcome"}],` +
						`"text":"Hi","to":["Someone@Example.com"],"topic_id":"b6d24b8e-af0b-4c3c-be0c-359bbd97381e"}`
					if got := strings.TrimSpace(string(reqs[0].Body)); got != want {
						return fmt.Errorf("body = %s\nwant   %s", got, want)
					}
					if got, want := reqs[0].Header.Get("Idempotency-Key"), sha256Hex(reqs[0].Body); got != want {
						return fmt.Errorf("Idempotency-Key = %q, want the body's sha256 %q", got, want)
					}
					if _, _, ok := acctest.Fake().Collection(fakeresend.EmailsCollection).Find(func(e map[string]any) bool {
						return e["subject"] == "Welcome"
					}); !ok {
						return fmt.Errorf("the fake did not record the email as sent")
					}
					return nil
				}),
			},
		},
		resource.TestStep{
			PreConfig: resetRequests,
			Config: trigger("schedule", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from            = "hello@example.com"
    to              = ["someone@example.com"]
    subject         = "Later"
    text            = "Hi"
    scheduled_at    = "in 1 hour"
    idempotency_key = "welcome-2026-12-04"`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := posts("POST", "/emails")
					if len(reqs) != 1 {
						return fmt.Errorf("got %d POST /emails, want 1", len(reqs))
					}
					if got := reqs[0].Header.Get("Idempotency-Key"); got != "welcome-2026-12-04" {
						return fmt.Errorf("Idempotency-Key = %q, want the explicit key", got)
					}
					var body map[string]any
					if err := json.Unmarshal(reqs[0].Body, &body); err != nil {
						return err
					}
					if body["scheduled_at"] != "in 1 hour" {
						return fmt.Errorf("scheduled_at = %v", body["scheduled_at"])
					}
					return nil
				}),
			},
		},
	)
}

// TestAccEmailSendAction_idempotent invokes the same send twice: both carry
// the same default key and the fake, like Resend, delivers once.
func TestAccEmailSendAction_idempotent(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	send := action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["once@example.com"]
    subject = "Once"
    text    = "Only once"`)
	actionCase(t, resource.TestStep{
		PreConfig: resetRequests,
		Config:    trigger("first", "action.resend_email_send.test") + trigger("second", "action.resend_email_send.test") + send,
		ConfigStateChecks: []statecheck.StateCheck{
			acctest.CheckFunc(func() error {
				reqs := posts("POST", "/emails")
				if len(reqs) != 2 {
					return fmt.Errorf("got %d POST /emails, want 2", len(reqs))
				}
				if a, b := reqs[0].Header.Get("Idempotency-Key"), reqs[1].Header.Get("Idempotency-Key"); a == "" || a != b {
					return fmt.Errorf("keys %q and %q, want the same non-empty key", a, b)
				}
				n := 0
				for _, e := range acctest.Fake().Collection(fakeresend.EmailsCollection).List() {
					if fmt.Sprint(e["to"]) == "[once@example.com]" {
						n++
					}
				}
				if n != 1 {
					return fmt.Errorf("%d emails delivered, want 1", n)
				}
				return nil
			}),
		},
	})
}

// TestAccEmailSendAction_template sends a template with typed variables.
func TestAccEmailSendAction_template(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	actionCase(t, resource.TestStep{
		PreConfig: resetRequests,
		Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from     = "hello@example.com"
    to       = ["someone@example.com"]
    template = {
      id        = "welcome"
      variables = { name = "Ann", seats = 3, big = 12345678901234567890, pro = true }
    }`),
		ConfigStateChecks: []statecheck.StateCheck{
			acctest.CheckFunc(func() error {
				reqs := posts("POST", "/emails")
				if len(reqs) != 1 {
					return fmt.Errorf("got %d POST /emails, want 1", len(reqs))
				}
				const want = `{"from":"hello@example.com","template":{"id":"welcome","variables":{"big":12345678901234567890,"name":"Ann","pro":true,"seats":3}},"to":["someone@example.com"]}`
				if got := strings.TrimSpace(string(reqs[0].Body)); got != want {
					return fmt.Errorf("body = %s\nwant   %s", got, want)
				}
				return nil
			}),
		},
	})
}

// TestAccEmailSendAction_templateFrom sends a template without from, so the
// template's sender is used; a template without one is rejected by Resend.
func TestAccEmailSendAction_templateFrom(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	acctest.Fake().Seed(fakeresend.TemplatesCollection, map[string]any{"id": "tmpl-with-from", "from": "Acme <t@example.com>"})
	acctest.Fake().Seed(fakeresend.TemplatesCollection, map[string]any{"id": "tmpl-without-from", "from": nil})
	t.Run("with from", func(t *testing.T) {
		actionCase(t, resource.TestStep{
			PreConfig: resetRequests,
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    to       = ["someone@example.com"]
    template = { id = "tmpl-with-from" }`),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := posts("POST", "/emails")
					if len(reqs) != 1 {
						return fmt.Errorf("got %d POST /emails, want 1", len(reqs))
					}
					const want = `{"template":{"id":"tmpl-with-from"},"to":["someone@example.com"]}`
					if got := strings.TrimSpace(string(reqs[0].Body)); got != want {
						return fmt.Errorf("body = %s\nwant   %s", got, want)
					}
					return nil
				}),
			},
		})
	})
	t.Run("without from", func(t *testing.T) {
		actionCase(t, resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    to       = ["someone@example.com"]
    template = { id = "tmpl-without-from" }`),
			ExpectError: regexp.MustCompile("Missing `from`\\s+field"),
		})
	})
}

func TestAccEmailSendAction_templateConflictsWithHTML(t *testing.T) {
	actionCase(t,
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from     = "hello@example.com"
    to       = ["someone@example.com"]
    html     = "<p>Hi</p>"
    template = { id = "welcome" }`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*template`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    subject = "Empty"`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*(html|text)`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from = "hello@example.com"
    to   = ["someone@example.com"]
    text = "No subject"`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*template`),
		},
	)
}

func TestAccEmailSendAction_invalid(t *testing.T) {
	actionCase(t,
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["someone@example.com", null]
    subject = "Hi"
    text    = "Hi"`),
			ExpectError: regexp.MustCompile(`(?s)Null List Value`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    cc      = [null]
    subject = "Hi"
    text    = "Hi"`),
			ExpectError: regexp.MustCompile(`(?s)Null List Value`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    headers = { "X-Ref" = null }
    subject = "Hi"
    text    = "Hi"`),
			ExpectError: regexp.MustCompile(`(?s)Null Map Value`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    subject = "Hi"
    text    = "Hi"
    tags    = [{ name = "bad tag", value = "x" }]`),
			ExpectError: regexp.MustCompile(`(?s)must be 1 to 256 ASCII letters`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from        = "hello@example.com"
    to          = ["someone@example.com"]
    subject     = "Hi"
    text        = "Hi"
    attachments = [{ filename = "a.txt", content = "not base64!", path = "https://example.com/a.txt" }]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid attachment content`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from        = "hello@example.com"
    to          = ["someone@example.com"]
    subject     = "Hi"
    text        = "Hi"
    attachments = [{ filename = "a.txt" }]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*content`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", `
    from     = "hello@example.com"
    to       = ["someone@example.com"]
    template = { id = "welcome", variables = ["a"] }`),
			ExpectError: regexp.MustCompile(`(?s)Invalid template variables`),
		},
	)
}

// attachmentSecret is attachment content passed as a sensitive value.
var attachmentSecret = base64.StdEncoding.EncodeToString([]byte("tfacc-sensitive-attachment-body"))

// TestAccEmailSendAction_attachments sends one attachment by content (with
// sensitive()) and one by URL. Write-only is not an option:
// terraform-plugin-framework v1.19 rejects non-null write-only action values.
func TestAccEmailSendAction_attachments(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	actionCase(t, resource.TestStep{
		PreConfig: resetRequests,
		Config: trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", fmt.Sprintf(`
    from        = "hello@example.com"
    to          = ["someone@example.com"]
    subject     = "Invoice"
    text        = "Attached."
    attachments = [
      { filename = "invoice.txt", content = sensitive(%q), content_type = "text/plain" },
      { path = "https://example.com/terms.pdf", filename = "terms.pdf" },
    ]`, attachmentSecret)),
		ConfigPlanChecks: resource.ConfigPlanChecks{
			PreApply: []plancheck.PlanCheck{contentSensitiveInPlan{}},
		},
		ConfigStateChecks: []statecheck.StateCheck{
			acctest.CheckFunc(func() error {
				reqs := posts("POST", "/emails")
				if len(reqs) != 1 {
					return fmt.Errorf("got %d POST /emails, want 1", len(reqs))
				}
				var body struct {
					Attachments []map[string]string `json:"attachments"`
				}
				if err := json.Unmarshal(reqs[0].Body, &body); err != nil {
					return err
				}
				want := []map[string]string{
					{"filename": "invoice.txt", "content": attachmentSecret, "content_type": "text/plain"},
					{"filename": "terms.pdf", "path": "https://example.com/terms.pdf"},
				}
				if fmt.Sprint(body.Attachments) != fmt.Sprint(want) {
					return fmt.Errorf("attachments = %v, want %v", body.Attachments, want)
				}
				return nil
			}),
		},
	})
}

// contentSensitiveInPlan checks that the plan holds the action invocation
// with the attachment content marked sensitive.
type contentSensitiveInPlan struct{}

func (contentSensitiveInPlan) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	if len(req.Plan.ActionInvocations) != 1 {
		resp.Error = fmt.Errorf("plan has %d action invocations, want 1", len(req.Plan.ActionInvocations))
		return
	}
	inv := req.Plan.ActionInvocations[0]
	sensitive, _ := json.Marshal(inv.ConfigSensitive)
	if !strings.HasPrefix(string(sensitive), `{"attachments":[{"content":true},{}]`) {
		resp.Error = fmt.Errorf("config_sensitive = %s, want the first attachment's content marked", sensitive)
		return
	}
	values, _ := json.Marshal(inv.ConfigValues)
	if !strings.Contains(string(values), "invoice.txt") {
		resp.Error = fmt.Errorf("config_values = %s, want the attachment's filename", values)
	}
}

// TestAccEmailSendAction_validationFromVariables checks validation reruns at
// invoke: Terraform validates actions while variable values are unknown, so a
// missing sender, subject or body from a variable would otherwise reach the API.
func TestAccEmailSendAction_validationFromVariables(t *testing.T) {
	const none = `
variable "none" {
  type    = string
  default = null
}
`
	send := func(body string) string {
		return none + trigger("send", "action.resend_email_send.test") + action("resend_email_send", "test", body)
	}
	// Each case is its own test: a failed action leaves the trigger created,
	// so a later step would not invoke the action again.
	cases := map[string]struct{ body, want string }{
		"no from": {`
    from    = var.none
    to      = ["someone@example.com"]
    subject = "Hi"
    text    = "Hi"`, `(?s)Invalid Attribute Combination.*from`},
		"no subject or template": {`
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    subject = var.none
    text    = "Hi"`, `(?s)Invalid Attribute Combination.*template`},
		"no body or template": {`
    from    = "hello@example.com"
    to      = ["someone@example.com"]
    subject = "Hi"
    text    = var.none`, `(?s)Invalid Attribute Combination.*(html|text)`},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			actionCase(t, resource.TestStep{Config: send(tc.body), ExpectError: regexp.MustCompile(tc.want)})
		})
	}
}

// TestAccEmailBatchSendAction_validationFromVariables checks the same for a
// batch, inside the list of emails.
func TestAccEmailBatchSendAction_validationFromVariables(t *testing.T) {
	actionCase(t,
		resource.TestStep{
			Config: `
variable "none" {
  type    = string
  default = null
}
` + trigger("send", "action.resend_email_batch_send.test") + action("resend_email_batch_send", "test", `
    emails = [{
      from    = "hello@example.com"
      to      = ["someone@example.com"]
      subject = var.none
      text    = "Hi"
    }]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*template`),
		},
	)
}
