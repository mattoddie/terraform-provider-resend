package domain_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/querycheck"
	"github.com/hashicorp/terraform-plugin-testing/querycheck/queryfilter"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccDomainListResource_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	const list = "resend_domain.all"
	checks := []querycheck.QueryResultCheck{
		querycheck.ExpectLengthAtLeast(list, 1),
		querycheck.ExpectResourceDisplayName(list, queryfilter.ByDisplayName(knownvalue.StringExact(name)), knownvalue.StringExact(name)),
		querycheck.ExpectResourceKnownValues(list, queryfilter.ByDisplayName(knownvalue.StringExact(name)), []querycheck.KnownValueCheck{
			{Path: tfjsonpath.New("name"), KnownValue: knownvalue.StringExact(name)},
			{Path: tfjsonpath.New("region"), KnownValue: knownvalue.StringExact("us-east-1")},
			{Path: tfjsonpath.New("records"), KnownValue: knownvalue.MapSizeExact(3)},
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
			{
				Config: domainConfig(name, ""),
			},
			{
				Query: true,
				Config: `
provider "resend" {}

list "resend_domain" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: checks,
			},
		},
	})
}

// TestAccDomainListResource_trackingOmitted checks that the list resource
// reports open_tracking and click_tracking as null, not false, when Resend's
// response leaves them out.
func TestAccDomainListResource_trackingOmitted(t *testing.T) {
	acctest.SkipIfReal(t, "the fake leaves the tracking flags out")
	name := acctest.TestDomain(t)
	const list = "resend_domain.all"
	byName := queryfilter.ByDisplayName(knownvalue.StringExact(name))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, "  open_tracking = true\n"),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().OmitDomainTracking(fakeDomainID(t, name)) {
						t.Fatal("domain vanished from the fake")
					}
				},
				Query: true,
				Config: `
provider "resend" {}

list "resend_domain" "all" {
  provider         = resend
  include_resource = true
}
`,
				QueryResultChecks: []querycheck.QueryResultCheck{
					querycheck.ExpectResourceKnownValues(list, byName, []querycheck.KnownValueCheck{
						{Path: tfjsonpath.New("open_tracking"), KnownValue: knownvalue.Null()},
						{Path: tfjsonpath.New("click_tracking"), KnownValue: knownvalue.Null()},
					}),
				},
			},
		},
	})
}
