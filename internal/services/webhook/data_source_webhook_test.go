package webhook_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccWebhookDataSource_basic(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_webhook.by_id", "data.resend_webhook.by_endpoint"} {
		for _, attr := range []string{"id", "endpoint", "events", "enabled", "created_at", "signing_secret"} {
			checks = append(checks, statecheck.CompareValuePairs(hookAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("enabled"), knownvalue.Bool(false)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("signing_secret"), knownvalue.StringRegexp(secretPattern)),
			statecheck.ExpectSensitiveValue(ds, tfjsonpath.New("signing_secret")))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent", "email.bounced"]`, "  enabled = false") + `
data "resend_webhook" "by_id" {
  id = resend_webhook.test.id
}

data "resend_webhook" "by_endpoint" {
  endpoint = resend_webhook.test.endpoint
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccWebhookDataSource_errors(t *testing.T) {
	endpoint := endpointFor(t, "/shared")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_webhook" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_webhook" "both" {
  id       = "d91cd9bd-1176-453e-8fc1-35364d380206"
  endpoint = "https://example.com"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_webhook" "missing" { endpoint = "https://tfacc-does-not-exist.example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend webhook has the endpoint`),
			},
			{
				Config:      `data "resend_webhook" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend webhook has the ID`),
			},
			{
				// Endpoints are not unique; one that matches two webhooks is
				// an error.
				Config: `
resource "resend_webhook" "a" {
  endpoint = "` + endpoint + `"
  events   = ["email.sent"]
}

resource "resend_webhook" "b" {
  endpoint = "` + endpoint + `"
  events   = ["email.bounced"]
}

data "resend_webhook" "dup" {
  endpoint   = "` + endpoint + `"
  depends_on = [resend_webhook.a, resend_webhook.b]
}
`,
				ExpectError: regexp.MustCompile(`More than one Resend webhook has the endpoint`),
			},
		},
	})
}

func TestAccWebhooksDataSource_basic(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: webhookConfig(endpoint, `["email.sent"]`, "") + `
data "resend_webhooks" "all" {
  depends_on = [resend_webhook.test]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					// Newest first, so the new webhook leads.
					statecheck.ExpectKnownValue("data.resend_webhooks.all", tfjsonpath.New("webhooks"), knownvalue.ListPartial(map[int]knownvalue.Check{
						0: knownvalue.ObjectPartial(map[string]knownvalue.Check{
							"endpoint":   knownvalue.StringExact(endpoint),
							"id":         knownvalue.NotNull(),
							"created_at": knownvalue.NotNull(),
							"enabled":    knownvalue.Bool(true),
							"events":     knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("email.sent")}),
						}),
					})),
				},
			},
		},
	})
}
