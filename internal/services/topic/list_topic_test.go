package topic_test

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

func TestAccTopicListResource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	const list = "resend_topic.all"
	byName := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byName, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("name"), KnownValue: str(name)},
			{Path: tfjsonpath.New("description"), KnownValue: str("Hello")},
			{Path: tfjsonpath.New("visibility"), KnownValue: str("public")},
			{Path: tfjsonpath.New("default_subscription"), KnownValue: str("opt_in")},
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
			{Config: topicConfig(name, "opt_in", `
  description = "Hello"
  visibility  = "public"`)},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_topic" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}
