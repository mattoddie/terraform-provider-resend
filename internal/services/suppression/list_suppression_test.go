package suppression_test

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

func TestAccSuppressionListResource_basic(t *testing.T) {
	email := testEmail(t)
	const list = "resend_suppression.all"
	byEmail := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(email) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byEmail, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("email"), KnownValue: str(email)},
			{Path: tfjsonpath.New("origin"), KnownValue: str("manual")},
			{Path: tfjsonpath.New("source_id"), KnownValue: knownvalue.Null()},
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
			{Config: suppressionConfig(email)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_suppression" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}

// TestAccSuppressionListResource_originFilter checks that origin narrows the
// list: manual suppressions are not listed under origin "bounce".
func TestAccSuppressionListResource_originFilter(t *testing.T) {
	acctest.SkipIfReal(t, "relies on the fake holding no bounce suppressions")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: suppressionConfig(email)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_suppression" "bounces" {
  provider = resend
  config {
    origin = "bounce"
  }
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{querycheck.ExpectLength("resend_suppression.bounces", 0)},
			},
		},
	})
}
