package topic_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccTopicsDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	const ds = "data.resend_topics.all"
	// Against the real API the account holds other topics too.
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("topics"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("topics"), knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":                   knownvalue.NotNull(),
				"name":                 str(name),
				"description":          str("Hello"),
				"visibility":           str("public"),
				"default_subscription": str("opt_out"),
				"created_at":           knownvalue.NotNull(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_out", `
  description = "Hello"
  visibility  = "public"`) + `
data "resend_topics" "all" {
  depends_on = [resend_topic.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
