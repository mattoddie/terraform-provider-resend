package inbox_test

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

func TestAccInboxListResource_basic(t *testing.T) {
	address := testAddress(t, testDomain(t))
	const list = "resend_inbox.all"
	byAddress := queryfilter.ByDisplayName(knownvalue.StringRegexp(regexp.MustCompile(`^` + regexp.QuoteMeta(address) + `$`)))
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceKnownValues(list, byAddress, []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("id"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("email_address"), KnownValue: str(address)},
			{Path: tfjsonpath.New("name"), KnownValue: str("Support")},
			{Path: tfjsonpath.New("from_name"), KnownValue: str("Team")},
			// The list lacks these; the provider reads each inbox for them.
			{Path: tfjsonpath.New("forwarding"), KnownValue: knownvalue.Bool(true)},
			{Path: tfjsonpath.New("receiving_address"), KnownValue: knownvalue.NotNull()},
			{Path: tfjsonpath.New("domain_id"), KnownValue: knownvalue.NotNull()},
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
			{Config: inboxConfig(address, "  name = \"Support\"\n  from_name = \"Team\"\n  forwarding = true")},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}

func TestAccInboxListResource_limit(t *testing.T) {
	acctest.SkipIfReal(t, "counts the inboxes of the fake")
	domain := testDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: inboxConfig(testAddress(t, domain), "") + `
resource "resend_inbox" "second" {
  email_address = "` + testAddress(t, domain) + `"
  depends_on    = [resend_inbox.test]
}
`},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_inbox" "some" {
  provider = resend
  limit    = 1
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{querycheck.ExpectLength("resend_inbox.some", 1)},
			},
		},
	})
}
