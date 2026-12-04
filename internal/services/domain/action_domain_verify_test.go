package domain_test

import (
	"net/http"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

// TestAccDomainVerifyAction_basic invokes resend_domain_verify from an
// action_trigger, which needs Terraform 1.14. Against the fake it checks the
// verify request; against the real API, that the domain is no longer
// not_started.
func TestAccDomainVerifyAction_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
			},
			{
				PreConfig: resetRequests,
				Config: domainConfig(name, "") + triggerConfig("action.resend_domain_verify.test") + `
action "resend_domain_verify" "test" {
  config {
    domain_id = resend_domain.test.id
  }
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests(http.MethodPost, "/domains/[^/]+/verify", 1),
				},
			},
			{
				// The refresh reads the status the verification left.
				Config: domainConfig(name, "") + `
data "resend_domain" "after" {
  id = resend_domain.test.id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_domain.after", tfjsonpath.New("status"),
						knownvalue.StringRegexp(regexpNotStarted)),
				},
			},
		},
	})
}

// regexpNotStarted matches every domain status but not_started.
var regexpNotStarted = regexp.MustCompile(`^(pending|verified|partially_verified|partially_failed|failed)$`)
