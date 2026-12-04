package domain_test

import (
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

const forgeAddr = "resend_domain_forge.test"

// forgeConfig is a resend_domain "test" with the given name and a
// resend_domain_forge "test" for it with the given extra arguments.
func forgeConfig(name, extra string) string {
	return domainConfig(name, "") + `
resource "resend_domain_forge" "test" {
  domain_id = resend_domain.test.id
` + extra + `
}
`
}

// TestAccDomainForge_destroyWarns enables Forge, then removes the resource:
// Forge cannot be disabled, so destroying only forgets it (with a warning,
// see TestDomainForgeDelete_warns) and sends nothing to the API.
func TestAccDomainForge_destroyWarns(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    forgeConfig(name, `  custom_return_path = "bounces"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(forgeAddr, tfjsonpath.New("id"), domainAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("custom_return_path"), knownvalue.StringExact("bounces")),
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("records"), knownvalue.MapPartial(map[string]knownvalue.Check{
						"spf_cname": knownvalue.ObjectPartial(map[string]knownvalue.Check{
							"name": knownvalue.StringExact("bounces"),
							"type": knownvalue.StringExact("CNAME"),
						}),
					})),
					expectRequests(http.MethodPost, "/domains/[^/]+/forge", 1),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				Config: forgeConfig(name, `  custom_return_path = "outbound"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(forgeAddr, plancheck.ResourceActionReplace)},
				},
			},
			{
				PreConfig: resetRequests,
				Config:    domainConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(forgeAddr, plancheck.ResourceActionDestroy)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests(http.MethodDelete, "/domains/[^/]+/forge", 0),
					expectRequests(http.MethodPost, "/domains/[^/]+/forge", 0),
					expectRequests(http.MethodDelete, "/domains/[^/]+", 0),
				},
			},
		},
	})
}
