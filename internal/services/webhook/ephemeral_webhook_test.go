package webhook_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/echoprovider"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

// echoFactories are the provider factories plus the echo provider, which
// surfaces ephemeral values in its resource's state for checks.
func echoFactories() map[string]func() (tfprotov6.ProviderServer, error) {
	factories := map[string]func() (tfprotov6.ProviderServer, error){
		"echo": echoprovider.NewProviderServer(),
	}
	for k, v := range acctest.ProtoV6ProviderFactories {
		factories[k] = v
	}
	return factories
}

// TestAccWebhookEphemeral_basic opens the ephemeral webhook for a managed one
// and checks it reports the same attributes and signing secret as the
// resource.
func TestAccWebhookEphemeral_basic(t *testing.T) {
	endpoint := endpointFor(t, "/hooks")
	hook := webhookConfig(endpoint, `["email.sent", "email.bounced"]`, "  enabled = false")
	withEphemeral := hook + `
ephemeral "resend_webhook" "test" {
  id = resend_webhook.test.id
}

provider "echo" {
  data = ephemeral.resend_webhook.test
}

resource "echo" "webhook" {}
`
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, attr := range []string{"id", "endpoint", "events", "enabled", "created_at", "signing_secret"} {
		checks = append(checks, statecheck.CompareValuePairs(hookAddr, tfjsonpath.New(attr),
			"echo.webhook", tfjsonpath.New("data").AtMapKey(attr), same))
	}
	checks = append(checks,
		statecheck.ExpectKnownValue("echo.webhook", tfjsonpath.New("data").AtMapKey("signing_secret"),
			knownvalue.StringRegexp(regexp.MustCompile(`^whsec_`))),
		statecheck.ExpectKnownValue("echo.webhook", tfjsonpath.New("data").AtMapKey("enabled"), knownvalue.Bool(false)),
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: echoFactories(),
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)},
		Steps: []resource.TestStep{
			// The webhook exists before the ephemeral resource reads it.
			{Config: hook},
			{Config: withEphemeral, ConfigStateChecks: checks},
		},
	})
}

func TestAccWebhookEphemeral_missing(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: echoFactories(),
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_10_0)},
		Steps: []resource.TestStep{
			{
				Config: `
ephemeral "resend_webhook" "missing" {
  id = "d91cd9bd-1176-453e-8fc1-35364d380206"
}

provider "echo" {
  data = ephemeral.resend_webhook.missing
}

resource "echo" "webhook" {}
`,
				ExpectError: regexp.MustCompile(`No Resend webhook has the ID`),
			},
		},
	})
}
