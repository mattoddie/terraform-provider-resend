package domain_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccDomainDataSource_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_domain.by_id", "data.resend_domain.by_name"} {
		for _, attr := range []string{"id", "name", "status", "region", "created_at", "capabilities", "open_tracking", "click_tracking"} {
			checks = append(checks, statecheck.CompareValuePairs(domainAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks,
			statecheck.CompareValuePairs(domainAddr, tfjsonpath.New("records").AtMapKey("dkim"), ds, tfjsonpath.New("records").AtMapKey("dkim"), same),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("records"), knownvalue.MapSizeExact(3)),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, "") + `
data "resend_domain" "by_id" {
  id = resend_domain.test.id
}

data "resend_domain" "by_name" {
  name = resend_domain.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccDomainDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_domain" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_domain" "both" {
  id   = "d91cd9bd-1176-453e-8fc1-35364d380206"
  name = "example.com"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_domain" "missing" { name = "tfacc-does-not-exist.example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend domain is named`),
			},
		},
	})
}

// TestAccDomainDataSources_trackingOmitted checks that resend_domain and
// resend_domains report open_tracking and click_tracking as null, not false,
// when Resend's response leaves them out.
func TestAccDomainDataSources_trackingOmitted(t *testing.T) {
	acctest.SkipIfReal(t, "the fake leaves the tracking flags out")
	name := acctest.TestDomain(t)
	tracking := `
  open_tracking  = true
  click_tracking = true
`
	dataSources := `
data "resend_domain" "by_id" {
  id = resend_domain.test.id
}

data "resend_domains" "all" {
  depends_on = [resend_domain.test]
}
`
	item := func(c knownvalue.Check) knownvalue.Check {
		return knownvalue.ListExact([]knownvalue.Check{knownvalue.ObjectPartial(map[string]knownvalue.Check{
			"open_tracking": c, "click_tracking": c,
		})})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, tracking) + dataSources,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_domain.by_id", tfjsonpath.New("open_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("data.resend_domain.by_id", tfjsonpath.New("click_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue("data.resend_domains.all", tfjsonpath.New("domains"), item(knownvalue.Bool(true))),
				},
			},
			{
				PreConfig: func() {
					if !acctest.Fake().OmitDomainTracking(fakeDomainID(t, name)) {
						t.Fatal("domain vanished from the fake")
					}
				},
				Config: domainConfig(name, tracking) + dataSources,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_domain.by_id", tfjsonpath.New("open_tracking"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.resend_domain.by_id", tfjsonpath.New("click_tracking"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.resend_domains.all", tfjsonpath.New("domains"), item(knownvalue.Null())),
				},
			},
		},
	})
}
