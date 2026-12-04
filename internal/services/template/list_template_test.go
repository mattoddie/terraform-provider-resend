package template_test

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

func TestAccTemplateListResource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	const list = "resend_template.all"
	byName := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byName, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("name"), KnownValue: str(name)},
			{Path: tfjsonpath.New("alias"), KnownValue: str(name)},
			{Path: tfjsonpath.New("html"), KnownValue: str(defaultHTML)},
			{Path: tfjsonpath.New("status"), KnownValue: str("published")},
			{Path: tfjsonpath.New("publish"), KnownValue: knownvalue.Bool(true)},
			{Path: tfjsonpath.New("variables"), KnownValue: knownvalue.ListSizeExact(1)},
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
			{Config: templateConfig(name, "")},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_template" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}
