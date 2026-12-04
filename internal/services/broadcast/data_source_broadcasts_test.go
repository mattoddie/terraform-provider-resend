package broadcast_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccBroadcastsDataSource_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	const ds = "data.resend_broadcasts.all"
	// Against the real API the account holds other broadcasts too.
	checks := []statecheck.StateCheck{attr(ds, "broadcasts", knownvalue.NotNull())}
	if acctest.UsingFake() {
		checks = append(checks, attr(ds, "broadcasts", knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":           knownvalue.NotNull(),
				"name":         str(name),
				"segment_id":   knownvalue.NotNull(),
				"status":       str("draft"),
				"created_at":   knownvalue.NotNull(),
				"scheduled_at": knownvalue.Null(),
				"sent_at":      knownvalue.Null(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.broadcast(name, "Hello", "") + `
data "resend_broadcasts" "all" {
  depends_on = [resend_broadcast.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
