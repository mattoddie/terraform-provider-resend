package webhook_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// eventCheck matches one item of resend_webhook_events.
func eventCheck(id, typ, status string) knownvalue.Check {
	return knownvalue.ObjectExact(map[string]knownvalue.Check{
		"id":         knownvalue.StringExact(id),
		"type":       knownvalue.StringExact(typ),
		"status":     knownvalue.StringExact(status),
		"created_at": knownvalue.NotNull(),
	})
}

// TestAccWebhookEventsDataSource_empty lists a new webhook, which has no
// events yet; it also runs against the real API.
func TestAccWebhookEventsDataSource_empty(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, "") + `
data "resend_webhook_events" "all" {
  webhook_id = resend_webhook.test.id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_webhook_events.all", tfjsonpath.New("events"), knownvalue.ListSizeExact(0)),
				},
			},
		},
	})
}

// TestAccWebhookEventsDataSource_basic lists seeded events, newest first,
// filtered by status and bounded by limit, and reads one with its attempts.
// Events cannot be made to exist on demand against the real API.
func TestAccWebhookEventsDataSource_basic(t *testing.T) {
	acctest.SkipIfReal(t, "needs webhook events, which only the fake can seed")
	endpoint := endpointFor(t, "/hooks")
	const (
		delivered = "msg_2ZbUCwvGmIT4mLIN6d3Yz0Ainbd"
		failed    = "msg_1srOrx2ZWZBpBUvZwXKQmoEYga2"
		retrying  = "msg_3aQ9fWm1kLx8pR2sT4vY6zB0cD5"
	)
	lists := webhookConfig(endpoint, `["email.sent", "email.bounced"]`, "") + `
data "resend_webhook_events" "all" {
  webhook_id = resend_webhook.test.id
}

data "resend_webhook_events" "failed" {
  webhook_id = resend_webhook.test.id
  status     = ["failed"]
}

data "resend_webhook_events" "newest" {
  webhook_id = resend_webhook.test.id
  limit      = 1
}

data "resend_webhook_event" "failed" {
  webhook_id = resend_webhook.test.id
  id         = data.resend_webhook_events.failed.events[0].id
}

data "resend_webhook_event" "retrying" {
  webhook_id = resend_webhook.test.id
  id         = "` + retrying + `"
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: webhookConfig(endpoint, `["email.sent", "email.bounced"]`, "")},
			{
				PreConfig: func() {
					hook := fakeWebhookID(t, endpoint)
					f := acctest.Fake()
					ok := f.SeedWebhookEventWith(hook, fakeresend.WebhookEventSeed{
						ID: delivered, Type: "email.sent", Status: "success",
						Attempts: []fakeresend.WebhookAttemptSeed{{HTTPStatusCode: 200, Response: `{"ok":true}`}},
					}) && f.SeedWebhookEventWith(hook, fakeresend.WebhookEventSeed{
						ID: failed, Type: "email.bounced", Status: "failed",
						Payload: map[string]any{
							"type": "email.bounced",
							"data": map[string]any{"to": []any{"someone@example.com"}, "subject": "Welcome"},
						},
						Attempts: []fakeresend.WebhookAttemptSeed{
							{HTTPStatusCode: 500, Response: "Internal Server Error"},
							{HTTPStatusCode: 502, Response: "Bad Gateway"},
						},
					}) && f.SeedWebhookEventWith(hook, fakeresend.WebhookEventSeed{
						ID: retrying, Type: "email.sent", Status: "pending",
					})
					if !ok {
						t.Fatal("webhook not found in the fake")
					}
				},
				Config: lists,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_webhook_events.all", tfjsonpath.New("events"), knownvalue.ListExact([]knownvalue.Check{
						eventCheck(retrying, "email.sent", "pending"),
						eventCheck(failed, "email.bounced", "failed"),
						eventCheck(delivered, "email.sent", "success"),
					})),
					statecheck.ExpectKnownValue("data.resend_webhook_events.failed", tfjsonpath.New("events"), knownvalue.ListExact([]knownvalue.Check{
						eventCheck(failed, "email.bounced", "failed"),
					})),
					statecheck.ExpectKnownValue("data.resend_webhook_events.newest", tfjsonpath.New("events"), knownvalue.ListExact([]knownvalue.Check{
						eventCheck(retrying, "email.sent", "pending"),
					})),

					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("type"), knownvalue.StringExact("email.bounced")),
					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("status"), knownvalue.StringExact("failed")),
					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("next_attempt_at"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("payload"),
						knownvalue.StringExact(`{"data":{"subject":"Welcome","to":["someone@example.com"]},"type":"email.bounced"}`)),
					statecheck.ExpectKnownValue("data.resend_webhook_event.failed", tfjsonpath.New("attempts"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"id": knownvalue.StringRegexp(regexp.MustCompile(`^atmpt_`)), "http_status_code": knownvalue.Int64Exact(502),
							"response": knownvalue.StringExact("Bad Gateway"), "sent_at": knownvalue.NotNull(),
						}),
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"id": knownvalue.StringRegexp(regexp.MustCompile(`^atmpt_`)), "http_status_code": knownvalue.Int64Exact(500),
							"response": knownvalue.StringExact("Internal Server Error"), "sent_at": knownvalue.NotNull(),
						}),
					})),

					statecheck.ExpectKnownValue("data.resend_webhook_event.retrying", tfjsonpath.New("next_attempt_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue("data.resend_webhook_event.retrying", tfjsonpath.New("attempts"), knownvalue.ListSizeExact(0)),
				},
			},
		},
	})
}

func TestAccWebhookEventsDataSource_errors(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_webhook_events" "missing" { webhook_id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend webhook has the ID`),
			},
			{
				Config: `
data "resend_webhook_events" "bad" {
  webhook_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  status     = ["delivered"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)status.*value must be one of`),
			},
			{
				Config: `
data "resend_webhook_events" "bad" {
  webhook_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  limit      = 1001
}
`,
				ExpectError: regexp.MustCompile(`(?s)limit.*between 1 and 1000`),
			},
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, "") + `
data "resend_webhook_event" "missing" {
  webhook_id = resend_webhook.test.id
  id         = "msg_doesnotexist"
}
`,
				ExpectError: regexp.MustCompile(`(?s)Webhook event not found.*has\s+no\s+event\s+with\s+the\s+ID\s+"msg_doesnotexist"`),
			},
		},
	})
}
