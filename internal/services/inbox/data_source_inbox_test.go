package inbox_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccInboxDataSource_basic(t *testing.T) {
	address := testAddress(t, testDomain(t))
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_inbox.by_id", "data.resend_inbox.by_address"} {
		for _, attr := range []string{"id", "email_address", "name", "from_name", "forwarding", "receiving_address", "domain_id", "created_at"} {
			if attr == "email_address" && ds == "data.resend_inbox.by_address" {
				continue
			}
			checks = append(checks, statecheck.CompareValuePairs(inboxAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("unread"), knownvalue.Int64Exact(0)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("drafts"), knownvalue.Int64Exact(0)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("last_received"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("updated_at"), knownvalue.NotNull()))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(address, "  from_name = \"Team\"\n  forwarding = true") + `
data "resend_inbox" "by_id" {
  id = resend_inbox.test.id
}

data "resend_inbox" "by_address" {
  email_address = "` + strings.ToUpper(address) + `"

  depends_on = [resend_inbox.test]
}
`,
				ConfigStateChecks: append(checks,
					statecheck.ExpectKnownValue("data.resend_inbox.by_id", tfjsonpath.New("forwarding"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("data.resend_inbox.by_id", tfjsonpath.New("from_name"), str("Team")),
					// The address is looked up in any case, and kept as written.
					statecheck.ExpectKnownValue("data.resend_inbox.by_address", tfjsonpath.New("email_address"), str(strings.ToUpper(address)))),
			},
		},
	})
}

func TestAccInboxDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_inbox" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_inbox" "missing" { email_address = "tfacc-nobody@example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend inbox has the email address`),
			},
			{
				Config:      `data "resend_inbox" "missing" { id = "` + missingID + `" }`,
				ExpectError: regexp.MustCompile(`No Resend inbox has the ID`),
			},
		},
	})
}
