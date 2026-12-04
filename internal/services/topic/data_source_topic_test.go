package topic_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccTopicDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_topic.by_id", "data.resend_topic.by_name"} {
		for _, attr := range []string{"id", "name", "description", "visibility", "default_subscription", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(topicAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("visibility"), str("public")))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_out", `
  description = "Hello"
  visibility  = "public"`) + `
data "resend_topic" "by_id" {
  id = resend_topic.test.id
}

data "resend_topic" "by_name" {
  name = resend_topic.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccTopicDataSource_errors(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_topic" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_topic" "both" {
  id   = "d91cd9bd-1176-453e-8fc1-35364d380206"
  name = "News"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_topic" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend topic has the name`),
			},
			{
				Config:      `data "resend_topic" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend topic has the ID`),
			},
			{
				// Topic names are not unique here; a name that matches two
				// topics is an error.
				Config: `
resource "resend_topic" "a" {
  name                 = "` + name + `"
  default_subscription = "opt_in"
}

resource "resend_topic" "b" {
  name                 = "` + name + `"
  default_subscription = "opt_out"
}

data "resend_topic" "dup" {
  name       = "` + name + `"
  depends_on = [resend_topic.a, resend_topic.b]
}
`,
				ExpectError: regexp.MustCompile(`Ambiguous topic name`),
			},
		},
	})
}
