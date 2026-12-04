package automation_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccAutomationListResource_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	const list = "resend_automation.all"
	byName := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byName, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("name"), KnownValue: str(name)},
			{Path: tfjsonpath.New("enabled"), KnownValue: knownvalue.Bool(false)},
			{Path: tfjsonpath.New("connections"), KnownValue: str(`[{"from":"start","to":"wait"}]`)},
			{Path: tfjsonpath.New("created_at"), KnownValue: knownvalue.NotNull()},
		}),
	}
	if acctest.UsingFake() {
		checks = append(checks, querycheck.ExpectLength(list, 1))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_automation" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}
