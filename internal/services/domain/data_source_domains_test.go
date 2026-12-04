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

func TestAccDomainsDataSource_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	inList := func(ds string) statecheck.StateCheck {
		return statecheck.CompareValueCollection(ds,
			[]tfjsonpath.Path{tfjsonpath.New("domains"), tfjsonpath.New("id")},
			domainAddr, tfjsonpath.New("id"), compare.ValuesSame())
	}
	checks := []statecheck.StateCheck{
		inList("data.resend_domains.all"),
		inList("data.resend_domains.same_status"),
		statecheck.ExpectKnownValue("data.resend_domains.same_status", tfjsonpath.New("domains"),
			knownvalue.ListPartial(map[int]knownvalue.Check{0: knownvalue.ObjectPartial(map[string]knownvalue.Check{
				"status": knownvalue.StringExact("not_started"),
			})})),
	}
	if acctest.UsingFake() {
		checks = append(checks,
			statecheck.ExpectKnownValue("data.resend_domains.all", tfjsonpath.New("domains"), knownvalue.ListSizeExact(1)),
			statecheck.ExpectKnownValue("data.resend_domains.other_status", tfjsonpath.New("domains"), knownvalue.ListSizeExact(0)),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, "") + `
data "resend_domains" "all" {
  depends_on = [resend_domain.test]
}

data "resend_domains" "same_status" {
  status = resend_domain.test.status
}

data "resend_domains" "other_status" {
  status     = "failed"
  depends_on = [resend_domain.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccDomainsDataSource_invalidStatus(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_domains" "bad" { status = "done" }`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Value Match`),
			},
		},
	})
}
