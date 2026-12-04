package email_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// TestAccEmailBatchSendAction_basic sends two emails in one request with one
// idempotency key for the whole batch.
func TestAccEmailBatchSendAction_basic(t *testing.T) {
	acctest.SkipIfReal(t, "sends real email and inspects the requests the fake recorded")
	actionCase(t, resource.TestStep{
		PreConfig: resetRequests,
		Config: trigger("send", "action.resend_email_batch_send.test") + action("resend_email_batch_send", "test", `
    emails = [
      {
        from    = "hello@example.com"
        to      = ["a@example.com"]
        subject = "One"
        text    = "First"
        tags    = [{ name = "batch", value = "b1" }]
      },
      {
        from         = "hello@example.com"
        to           = ["b@example.com", "c@example.com"]
        template     = { id = "welcome", variables = jsonencode({ name = "Bo", seats = 2 }) }
        scheduled_at = "in 1 hour"
      },
    ]`),
		ConfigStateChecks: []statecheck.StateCheck{
			acctest.CheckFunc(func() error {
				reqs := posts("POST", "/emails/batch")
				if len(reqs) != 1 {
					return fmt.Errorf("got %d POST /emails/batch, want 1", len(reqs))
				}
				const want = `[{"from":"hello@example.com","subject":"One","tags":[{"name":"batch","value":"b1"}],"text":"First","to":["a@example.com"]},` +
					`{"from":"hello@example.com","scheduled_at":"in 1 hour","template":{"id":"welcome","variables":{"name":"Bo","seats":2}},"to":["b@example.com","c@example.com"]}]`
				if got := strings.TrimSpace(string(reqs[0].Body)); got != want {
					return fmt.Errorf("body = %s\nwant   %s", got, want)
				}
				if got, want := reqs[0].Header.Get("Idempotency-Key"), sha256Hex(reqs[0].Body); got != want {
					return fmt.Errorf("Idempotency-Key = %q, want the body's sha256 %q", got, want)
				}
				n := 0
				for _, e := range acctest.Fake().Collection(fakeresend.EmailsCollection).List() {
					switch {
					case e["subject"] == "One" && e["last_event"] == "sent":
						n++
					case fmt.Sprint(e["to"]) == "[b@example.com c@example.com]" && e["last_event"] == "scheduled":
						n++
					}
				}
				if n != 2 {
					return fmt.Errorf("the fake recorded %d of the batch's emails as sent or scheduled, want 2", n)
				}
				return nil
			}),
		},
	})
}

func TestAccEmailBatchSendAction_invalid(t *testing.T) {
	actionCase(t,
		resource.TestStep{
			Config: trigger("send", "action.resend_email_batch_send.test") + action("resend_email_batch_send", "test", `
    emails = [{
      from     = "hello@example.com"
      to       = ["a@example.com"]
      text     = "Hi"
      template = { id = "welcome" }
    }]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid Attribute Combination.*template`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_batch_send.test") + action("resend_email_batch_send", "test", `
    emails = [{
      from     = "hello@example.com"
      to       = ["a@example.com"]
      template = { id = "welcome", variables = jsonencode(["a"]) }
    }]`),
			ExpectError: regexp.MustCompile(`(?s)Invalid template variables`),
		},
		resource.TestStep{
			Config: trigger("send", "action.resend_email_batch_send.test") + action("resend_email_batch_send", "test", `
    emails = []`),
			ExpectError: regexp.MustCompile(`(?s)list must contain at least 1 elements`),
		},
	)
}
