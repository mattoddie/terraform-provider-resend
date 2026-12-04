package segment_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccSegmentDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_segment.by_id", "data.resend_segment.by_name"} {
		for _, attr := range []string{"id", "name", "filter", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(segmentAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(name, "") + `
data "resend_segment" "by_id" {
  id = resend_segment.test.id
}

data "resend_segment" "by_name" {
  name = resend_segment.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccSegmentDataSource_filter(t *testing.T) {
	acctest.SkipIfReal(t, "uses a made-up filter; Resend does not document the filter conditions")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: segmentConfig(name, filterArg(filterA)) + `
data "resend_segment" "by_id" {
  id = resend_segment.test.id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					// The API returns the filter with its keys sorted.
					statecheck.ExpectKnownValue("data.resend_segment.by_id", tfjsonpath.New("filter"),
						str(`{"conditions":[{"field":"plan","value":"pro"}],"operator":"and"}`)),
				},
			},
		},
	})
}

func TestAccSegmentDataSource_errors(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_segment" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_segment" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend segment has the name`),
			},
			{
				Config:      `data "resend_segment" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend segment has the ID`),
			},
			{
				Config: `
resource "resend_segment" "a" {
  name = "` + name + `"
}

resource "resend_segment" "b" {
  name = "` + name + `"
}

data "resend_segment" "dup" {
  name       = "` + name + `"
  depends_on = [resend_segment.a, resend_segment.b]
}
`,
				ExpectError: regexp.MustCompile(`Ambiguous segment name`),
			},
		},
	})
}
