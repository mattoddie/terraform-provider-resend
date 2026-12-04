package template_test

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

func TestAccTemplateDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_template.by_id", "data.resend_template.by_alias"} {
		for _, attr := range []string{
			"id", "name", "alias", "from", "subject", "reply_to", "html", "text", "variables", "status",
			"current_version_id", "published_at", "has_unpublished_versions", "created_at", "updated_at",
		} {
			checks = append(checks, statecheck.CompareValuePairs(tplAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("variables"), knownvalue.ListSizeExact(7)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), str("published")),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, naturalFallbacks+`
  subject  = "Hello"
  reply_to = ["a@example.com"]`) + `
data "resend_template" "by_id" {
  id = resend_template.test.id
}

data "resend_template" "by_alias" {
  alias = resend_template.test.alias
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccTemplateDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_template" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_template" "both" {
  id    = "d91cd9bd-1176-453e-8fc1-35364d380206"
  alias = "welcome"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_template" "missing" { alias = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend template has the alias`),
			},
			{
				Config:      `data "resend_template" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend template has the id`),
			},
		},
	})
}
