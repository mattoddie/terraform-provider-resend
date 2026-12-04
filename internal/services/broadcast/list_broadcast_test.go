package broadcast_test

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

func TestAccBroadcastListResource_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	const list = "resend_broadcast.all"
	byName := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(name) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byName, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("name"), KnownValue: str(name)},
			{Path: tfjsonpath.New("subject"), KnownValue: str("Hello")},
			{Path: tfjsonpath.New("status"), KnownValue: str("draft")},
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
			{Config: c.broadcast(name, "Hello", "")},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_broadcast" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}

// TestAccBroadcastListResource_limit checks that limit caps the results.
func TestAccBroadcastListResource_limit(t *testing.T) {
	acctest.SkipIfReal(t, "counts every broadcast in the account")
	c := newConfig(t)
	name := acctest.RandomName(t)
	const list = "resend_broadcast.all"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: c.broadcast(name, "Hello", "") + `
resource "resend_broadcast" "second" {
  segment_id = resend_segment.seg.id
  from       = "` + c.from + `"
  subject    = "Second"
}
`},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_broadcast" "all" {
  provider = resend
  limit    = 1
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{querycheck.ExpectLength(list, 1)},
			},
		},
	})
}
