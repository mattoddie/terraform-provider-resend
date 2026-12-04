package broadcast_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccBroadcastDataSource_basic(t *testing.T) {
	c := newConfig(t)
	name, topic := acctest.RandomName(t), acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_broadcast.by_id", "data.resend_broadcast.by_name"} {
		for _, a := range []string{"id", "name", "segment_id", "from", "subject", "reply_to", "preview_text", "html", "text", "topic_id", "status", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(broadcastAddr, tfjsonpath.New(a), ds, tfjsonpath.New(a), same))
		}
	}
	checks = append(checks, attr("data.resend_broadcast.by_id", "status", str("draft")))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", fullArgs) + topicConfig(topic) + `
data "resend_broadcast" "by_id" {
  id = resend_broadcast.test.id
}

data "resend_broadcast" "by_name" {
  name = resend_broadcast.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccBroadcastDataSource_errors(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_broadcast" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_broadcast" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend broadcast has the name`),
			},
			{
				Config:      `data "resend_broadcast" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend broadcast has the ID`),
			},
			{
				Config: c.broadcast(name, "Hello", "") + `
resource "resend_broadcast" "twin" {
  segment_id = resend_segment.seg.id
  from       = ` + `"` + c.from + `"` + `
  name       = "` + name + `"
  subject    = "Twin"
}

data "resend_broadcast" "dup" {
  name       = "` + name + `"
  depends_on = [resend_broadcast.test, resend_broadcast.twin]
}
`,
				ExpectError: regexp.MustCompile(`Ambiguous broadcast name`),
			},
		},
	})
}
