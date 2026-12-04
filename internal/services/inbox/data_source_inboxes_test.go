package inbox_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccInboxesDataSource_basic(t *testing.T) {
	domain := testDomain(t)
	first, second := testAddress(t, domain), testAddress(t, domain)
	const ds = "data.resend_inboxes.all"
	item := func(address string, fromName knownvalue.Check) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{
			"id":            knownvalue.NotNull(),
			"email_address": str(address),
			"name":          str(address),
			"from_name":     fromName,
			"unread":        knownvalue.Int64Exact(0),
			"last_received": knownvalue.Null(),
			"created_at":    knownvalue.NotNull(),
			"updated_at":    knownvalue.NotNull(),
		})
	}
	// Against the real API the account holds other inboxes too.
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("inboxes"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		// Newest first.
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("inboxes"), knownvalue.ListExact([]knownvalue.Check{
			item(second, knownvalue.Null()), item(first, str("Team")),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(first, `  from_name = "Team"`) + `
resource "resend_inbox" "other" {
  email_address = "` + second + `"
  depends_on    = [resend_inbox.test]
}

data "resend_inboxes" "all" {
  depends_on = [resend_inbox.test, resend_inbox.other]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
