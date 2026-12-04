package contactproperty_test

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

func TestAccContactPropertyListResource_basic(t *testing.T) {
	key := randomKey(t)
	const list = "resend_contact_property.all"
	byKey := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(key) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byKey, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("key"), KnownValue: str(key)},
			{Path: tfjsonpath.New("type"), KnownValue: str("number")},
			{Path: tfjsonpath.New("fallback_value"), KnownValue: knownvalue.Float64Exact(9)},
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
			{Config: propertyConfig(key, "number", `  fallback_value = 9`)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_contact_property" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}
