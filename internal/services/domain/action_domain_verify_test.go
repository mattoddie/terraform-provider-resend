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
					// Without a scope, the request has no body: every record is checked.
					acctest.CheckFunc(func() error { return expectVerifyBodies("") }),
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

// TestAccDomainVerifyAction_forgeScope invokes resend_domain_verify with
// scope = ["forge"]: Resend refuses it until Forge is enabled, then checks
// only the Forge records.
func TestAccDomainVerifyAction_forgeScope(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	action := triggerConfig("action.resend_domain_verify.test") + `
action "resend_domain_verify" "test" {
  config {
    domain_id = resend_domain.test.id
    scope     = ["forge"]
  }
}
`
	forge := `
resource "resend_domain_forge" "test" {
  domain_id = resend_domain.test.id
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config:      domainConfig(name, "") + action,
				ExpectError: regexp.MustCompile(`Forge is not enabled on this domain`),
			},
			{
				Config: domainConfig(name, "") + forge,
			},
			{
				PreConfig: resetRequests,
				Config:    domainConfig(name, "") + forge + action,
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error { return expectVerifyBodies(`{"scope":["forge"]}`) }),
				},
			},
			{
				// The refresh sees the Forge record checked and the domain's
				// own status untouched.
				Config: domainConfig(name, "") + forge,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("records").AtMapKey("spf_cname").AtMapKey("status"),
						knownvalue.StringRegexp(regexp.MustCompile(`^(pending|verified)$`))),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("status"), knownvalue.StringExact("not_started")),
				},
			},
		},
	})
}

func TestAccDomainVerifyAction_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: triggerConfig("action.resend_domain_verify.test") + `
action "resend_domain_verify" "test" {
  config {
    domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
    scope     = ["sending"]
  }
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

// regexpNotStarted matches every domain status but not_started.
var regexpNotStarted = regexp.MustCompile(`^(pending|verified|partially_verified|partially_failed|failed)$`)
