package webhook_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

const replayEventID = "5d3b7a1e-0000-4000-8000-000000000001"

// TestAccWebhookEventReplayAction_basic invokes resend_webhook_event_replay
// from an action_trigger, which needs Terraform 1.14. The events of a real
// webhook cannot be made to exist on demand, so it runs against the fake,
// where the test seeds one.
func TestAccWebhookEventReplayAction_basic(t *testing.T) {
	acctest.SkipIfReal(t, "needs a webhook event, which only the fake can seed")
	endpoint := endpointFor(t, "/hooks")
	replay := webhookConfig(endpoint, `["email.sent"]`, "") + triggerConfig("action.resend_webhook_event_replay.test") + `
action "resend_webhook_event_replay" "test" {
  config {
    webhook_id = resend_webhook.test.id
    event_id   = "` + replayEventID + `"
  }
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().SeedWebhookEvent(fakeWebhookID(t, endpoint), replayEventID, "email.sent") {
						t.Fatal("webhook not found in the fake")
					}
					resetRequests()
				},
				Config: replay,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/webhooks/[^/]+/events/"+replayEventID+"/replay", 1),
				},
			},
		},
	})
}

func TestAccWebhookEventReplayAction_unknownEvent(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, "") + triggerConfig("action.resend_webhook_event_replay.test") + `
action "resend_webhook_event_replay" "test" {
  config {
    webhook_id = resend_webhook.test.id
    event_id   = "00000000-0000-4000-8000-000000000000"
  }
}
`,
				ExpectError: regexp.MustCompile(`Replaying webhook event`),
			},
		},
	})
}
