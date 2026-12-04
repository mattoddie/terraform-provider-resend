package domain_test

import (
	"context"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// startClaim claims name in the fake, as the resend_domain_claim action
// would, and returns the claim. The placeholder domain is deleted when the
// test ends.
func startClaim(t *testing.T, name string) (*clients.Clients, resend.DomainClaim) {
	t.Helper()
	c, err := acctest.Clients()
	if err != nil {
		t.Fatal(err)
	}
	claim, err := c.SDK.DomainClaims.CreateWithContext(context.Background(), &resend.CreateDomainClaimRequest{
		Name: name, Region: "eu-west-1",
	})
	if err != nil {
		t.Fatalf("claiming %s: %v", name, err)
	}
	t.Cleanup(func() { acctest.Fake().Delete(fakeresend.DomainsCollection, claim.DomainId) })
	return c, claim
}

func TestAccDomainClaimDataSource_basic(t *testing.T) {
	acctest.SkipIfReal(t, "a claim needs a domain verified by a second Resend team")
	name := acctest.TestDomain(t)
	c, claim := startClaim(t, name)
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_domain_claim.by_id", "data.resend_domain_claim.by_name"} {
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("id"), knownvalue.StringExact(claim.Id)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("domain_id"), knownvalue.StringExact(claim.DomainId)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("status"), knownvalue.StringExact("pending")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("region"), knownvalue.StringExact("eu-west-1")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("record"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"type":  knownvalue.StringExact("TXT"),
				"name":  knownvalue.StringExact(name),
				"value": knownvalue.StringExact(claim.Record.Value),
				"ttl":   knownvalue.StringExact("Auto"),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("blocked_reason"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("failure_reason"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("created_at"), knownvalue.NotNull()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("expires_at"), knownvalue.NotNull()),
		)
	}
	checks = append(checks,
		statecheck.ExpectKnownValue("data.resend_domain_claim.by_id", tfjsonpath.New("name"), knownvalue.StringExact(name)),
		// The configured spelling is kept.
		statecheck.ExpectKnownValue("data.resend_domain_claim.by_name", tfjsonpath.New("name"), knownvalue.StringExact(strings.ToUpper(name))),
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "resend_domain_claim" "by_id" {
  domain_id = "` + claim.DomainId + `"
}

data "resend_domain_claim" "by_name" {
  name = "` + strings.ToUpper(name) + `"
}
`,
				ConfigStateChecks: checks,
			},
			{
				// Once Resend has verified the claim, the next read shows it.
				PreConfig: func() {
					ctx := context.Background()
					if _, err := c.SDK.DomainClaims.VerifyWithContext(ctx, claim.DomainId); err != nil {
						t.Fatal(err)
					}
					if _, err := c.SDK.DomainClaims.GetWithContext(ctx, claim.DomainId); err != nil {
						t.Fatal(err)
					}
				},
				Config: `
data "resend_domain_claim" "by_id" {
  domain_id = "` + claim.DomainId + `"
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_domain_claim.by_id", tfjsonpath.New("status"), knownvalue.StringExact("completed")),
				},
			},
		},
	})
}

func TestAccDomainClaimDataSource_errors(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_domain_claim" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_domain_claim" "both" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  name      = "example.com"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_domain_claim" "missing" { name = "tfacc-does-not-exist.example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend domain is named`),
			},
			{
				// A domain that was never claimed has no claim.
				SkipFunc: func() (bool, error) { return !acctest.UsingFake(), nil },
				Config: domainConfig(name, "") + `
data "resend_domain_claim" "unclaimed" {
  domain_id = resend_domain.test.id
}
`,
				ExpectError: regexp.MustCompile(`Domain claim not found`),
			},
		},
	})
}
