package email_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// seedScheduled puts a scheduled email in the fake and returns its id.
func seedScheduled() string {
	return acctest.Fake().Seed(fakeresend.EmailsCollection, map[string]any{
		"from": "hello@example.com", "to": []any{"someone@example.com"}, "subject": "Later",
		"text": "Hi", "html": nil, "last_event": "scheduled", "scheduled_at": "2026-12-25 09:00:00+00",
		"created_at": "2026-12-04 10:00:00.000000+00",
	})
}

// afterEmail reads the email. Use it in the step after the action runs:
// Terraform 1.14 can read a data source before an action triggered in the
// same apply, even when it depends on the triggering resource.
func afterEmail(id string) string {
	return fmt.Sprintf(`
data "resend_email" "after" {
  id = %q
}
`, id)
}

// TestAccEmailRescheduleAndCancel reschedules then cancels an email.
func TestAccEmailRescheduleAndCancel(t *testing.T) {
	acctest.SkipIfReal(t, "needs a scheduled email")
	id := seedScheduled()
	reschedule := func() string {
		return trigger("reschedule", "action.resend_email_reschedule.test") + action("resend_email_reschedule", "test",
			fmt.Sprintf("    email_id     = %q\n    scheduled_at = \"2026-12-26T09:00:00Z\"", id))
	}
	cancel := func() string {
		return reschedule() + trigger("cancel", "action.resend_email_cancel.test") +
			action("resend_email_cancel", "test", fmt.Sprintf("    email_id = %q", id))
	}
	const after = "data.resend_email.after"
	actionCase(t,
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    reschedule(),
			ConfigStateChecks: []statecheck.StateCheck{
				acctest.CheckFunc(func() error {
					reqs := posts("PATCH", "/emails/"+id)
					if len(reqs) != 1 || string(reqs[0].Body) != `{"scheduled_at":"2026-12-26T09:00:00Z"}`+"\n" {
						return fmt.Errorf("PATCH requests = %v", reqs)
					}
					return nil
				}),
			},
		},
		resource.TestStep{
			Config: reschedule() + afterEmail(id),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(after, tfjsonpath.New("scheduled_at"), knownvalue.StringExact("2026-12-26T09:00:00Z")),
				statecheck.ExpectKnownValue(after, tfjsonpath.New("last_event"), knownvalue.StringExact("scheduled")),
			},
		},
		resource.TestStep{Config: cancel()},
		resource.TestStep{
			Config: cancel() + afterEmail(id),
			ConfigStateChecks: []statecheck.StateCheck{
				statecheck.ExpectKnownValue(after, tfjsonpath.New("last_event"), knownvalue.StringExact("canceled")),
			},
		},
		// A canceled email can no longer be rescheduled.
		resource.TestStep{
			Config: trigger("again", "action.resend_email_reschedule.test") + action("resend_email_reschedule", "test",
				fmt.Sprintf("    email_id     = %q\n    scheduled_at = \"in 1 hour\"", id)),
			ExpectError: regexp.MustCompile(`(?s)Rescheduling email.*Resend API error \(422`),
		},
	)
}
