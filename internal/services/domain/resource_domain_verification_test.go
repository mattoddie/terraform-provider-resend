package domain_test

import (
	"fmt"
	"net/http"
	"os"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const verificationAddr = "resend_domain_verification.test"

// verificationConfig is a resend_domain "test" with the given name and a
// resend_domain_verification "test" for it with the given extra arguments.
func verificationConfig(name, extra string) string {
	return domainConfig(name, "") + fmt.Sprintf(`
resource "resend_domain_verification" "test" {
  domain_id = resend_domain.test.id
%s
}
`, extra)
}

// TestAccDomainVerification_basic verifies a domain; the fake verifies it on
// the second poll. Against the real API, RESEND_TEST_DOMAIN's DNS records
// must be published.
func TestAccDomainVerification_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    verificationConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(verificationAddr, tfjsonpath.New("id"), domainAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(verificationAddr, tfjsonpath.New("domain_id"), domainAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("status"), knownvalue.StringExact("verified")),
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("verified_at"),
						knownvalue.StringRegexp(regexp.MustCompile(`^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\dZ$`))),
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("wait_for"),
						knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("sending")})),
					expectRequests(http.MethodPost, "/domains/[^/]+/verify", 1),
					// resend_domain reads the domain back once after creating it;
					// the verification reads it before requesting verification,
					// then polls twice: pending, then verified on the second poll.
					expectRequests(http.MethodGet, "/domains/[^/]+", 1+3),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// A longer timeout is an in-place change that verifies nothing.
				PreConfig: resetRequests,
				Config: verificationConfig(name, `
  timeouts = {
    create = "45m"
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(verificationAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests(http.MethodPost, "/domains/[^/]+/verify", 0),
				},
			},
			{
				// Waiting for more records verifies again.
				PreConfig: resetRequests,
				Config:    verificationConfig(name, `  wait_for = ["sending", "tracking"]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(verificationAddr, plancheck.ResourceActionReplace)},
				},
				// The domain has no tracking subdomain, so there is nothing to wait for.
				ExpectError: regexp.MustCompile(`Nothing to wait for`),
			},
			{
				// Checked before requesting verification: none was requested.
				PreConfig: func() {
					if acctest.UsingFake() {
						if n := requestCount(http.MethodPost, "/domains/[^/]+/verify"); n != 0 {
							t.Errorf("verify requests after a wait_for with nothing to wait for: %d, want 0", n)
						}
					}
				},
				Config: domainConfig(name, ""),
			},
		},
	})
}

// TestAccDomainVerification_timeout checks that a domain that never verifies
// fails with the records that are not verified, and that nothing is saved,
// so the next apply starts verifying again.
func TestAccDomainVerification_timeout(t *testing.T) {
	acctest.SkipIfReal(t, "needs a domain whose verification never completes")
	name := acctest.TestDomain(t)
	acctest.Fake().StallDomainVerification(name)
	config := verificationConfig(name, `
  timeouts = {
    create = "1s"
  }
`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      config,
				ExpectError: regexp.MustCompile(`spf_mx: .* \(pending\)`),
			},
			{
				Config: config,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction(verificationAddr, plancheck.ResourceActionCreate),
					},
				},
				ExpectError: regexp.MustCompile(`dkim: .* \(pending\)`),
			},
		},
	})
}

// TestAccDomainVerification_reverify checks that verification is requested
// again while the provider waits, and that a failed status before the timeout
// does not fail the apply: the fake fails the first verify request and
// verifies on the second.
func TestAccDomainVerification_reverify(t *testing.T) {
	acctest.SkipIfReal(t, "needs a domain whose first verification fails")
	name := acctest.TestDomain(t)
	acctest.Fake().FailDomainVerificationUntil(name, 2)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    verificationConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("status"), knownvalue.StringExact("verified")),
					// The second verify request verifies the domain; a slow
					// machine can send one more before the read that sees it.
					expectRequestsAtLeast(http.MethodPost, "/domains/[^/]+/verify", 2),
				},
			},
		},
	})
}

// TestAccDomainVerification_disappears checks that a deleted domain takes the
// verification out of state, so both are created again.
func TestAccDomainVerification_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the domain behind Terraform's back through the fake")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: verificationConfig(name, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.DomainsCollection, fakeDomainID(t, name)) {
						t.Fatalf("domain %s not found in the fake", name)
					}
				},
				Config: verificationConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction(verificationAddr, plancheck.ResourceActionCreate),
					},
				},
			},
		},
	})
}

// TestAccDomainVerification_trackingCAAAdvisory checks that waiting for
// tracking waits for the tracking CNAME only: the fake's TrackingCAA record
// stays pending, and verification still completes.
func TestAccDomainVerification_trackingCAAAdvisory(t *testing.T) {
	acctest.SkipIfReal(t, "the fake keeps the TrackingCAA record pending")
	name := acctest.TestDomain(t)
	acctest.Fake().EmitTrackingCAA(true)
	t.Cleanup(func() { acctest.Fake().EmitTrackingCAA(false) })
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  tracking_subdomain = "links"`) + `
resource "resend_domain_verification" "test" {
  domain_id = resend_domain.test.id
  wait_for  = ["sending", "tracking"]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("status"), knownvalue.StringExact("verified")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("extra_records").AtMapKey("tracking_caa").AtMapKey("status"),
						knownvalue.StringExact("pending")),
				},
			},
		},
	})
}

func TestAccDomainVerification_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "resend_domain_verification" "test" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  wait_for  = []
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must contain at least 1`),
			},
			{
				Config: `
resource "resend_domain_verification" "test" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  wait_for  = ["sending", "inbound"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
			{
				Config: `
resource "resend_domain_verification" "test" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  scope     = []
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`must contain at least 1`),
			},
			{
				Config: `
resource "resend_domain_verification" "test" {
  domain_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  scope     = ["dkim"]
}
`,
				PlanOnly:    true,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

// forgeVerificationConfig is a receiving resend_domain "test", verified by
// resend_domain_verification "domain", with Forge enabled and a
// resend_domain_verification "test" with scope = ["forge"] after it.
func forgeVerificationConfig(name string) string {
	return domainConfig(name, `  capabilities = { sending = "enabled", receiving = "enabled" }`) + `
resource "resend_domain_verification" "domain" {
  domain_id = resend_domain.test.id
  wait_for  = ["sending", "receiving"]
}

resource "resend_domain_forge" "test" {
  domain_id = resend_domain_verification.domain.domain_id
}

resource "resend_domain_verification" "test" {
  domain_id = resend_domain_forge.test.domain_id
  wait_for  = ["sending", "receiving"]
  scope     = ["forge"]
}
`
}

// TestAccDomainVerification_forgeScope verifies the Forge records of a
// verified domain with scope = ["forge"]: every verify request carries the
// scope, and the wait ends once the new Forge records are verified.
func TestAccDomainVerification_forgeScope(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  capabilities = { sending = "enabled", receiving = "enabled" }`) + `
resource "resend_domain_verification" "domain" {
  domain_id = resend_domain.test.id
  wait_for  = ["sending", "receiving"]
}

resource "resend_domain_forge" "test" {
  domain_id = resend_domain_verification.domain.domain_id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("records").AtMapKey("spf_cname").AtMapKey("status"),
						knownvalue.StringExact("pending")),
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("records").AtMapKey("receiving_mx").AtMapKey("status"),
						knownvalue.StringExact("pending")),
				},
			},
			{
				// Read after the Forge records went pending: the domain is
				// partially verified.
				Config: domainConfig(name, `  capabilities = { sending = "enabled", receiving = "enabled" }`) + `
resource "resend_domain_verification" "domain" {
  domain_id = resend_domain.test.id
  wait_for  = ["sending", "receiving"]
}

resource "resend_domain_forge" "test" {
  domain_id = resend_domain_verification.domain.domain_id
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("status"), knownvalue.StringExact("partially_verified")),
				},
			},
			{
				PreConfig: resetRequests,
				Config:    forgeVerificationConfig(name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("status"), knownvalue.StringExact("verified")),
					statecheck.ExpectKnownValue(verificationAddr, tfjsonpath.New("scope"),
						knownvalue.SetExact([]knownvalue.Check{knownvalue.StringExact("forge")})),
					expectRequests(http.MethodPost, "/domains/[^/]+/verify", 1),
					acctest.CheckFunc(func() error { return expectVerifyBodies(`{"scope":["forge"]}`) }),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// The refresh sees the verified Forge records.
				Config: forgeVerificationConfig(name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(forgeAddr, tfjsonpath.New("records"), knownvalue.MapPartial(map[string]knownvalue.Check{
						"spf_cname":    knownvalue.ObjectPartial(map[string]knownvalue.Check{"status": knownvalue.StringExact("verified")}),
						"receiving_mx": knownvalue.ObjectPartial(map[string]knownvalue.Check{"status": knownvalue.StringExact("verified")}),
					})),
				},
			},
		},
	})
}

// TestAccDomainVerification_forgeScopeUnverified checks that scope = ["forge"]
// on a domain whose other records were never verified fails before
// requesting verification: a Forge-only check would never verify them.
func TestAccDomainVerification_forgeScopeUnverified(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config: domainConfig(name, "") + `
resource "resend_domain_forge" "test" {
  domain_id = resend_domain.test.id
}

resource "resend_domain_verification" "test" {
  domain_id = resend_domain_forge.test.domain_id
  scope     = ["forge"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)Records outside the scope are not verified.*dkim: .*\(not_started\)`),
			},
			{
				PreConfig: func() {
					if n := requestCount(http.MethodPost, "/domains/[^/]+/verify"); n != 0 {
						t.Errorf("verify requests: %d, want 0", n)
					}
				},
				Config: domainConfig(name, ""),
			},
		},
	})
}

// TestAccDomainVerification_forgeExample applies the resend_domain_forge
// example as documented: verify the domain, enable Forge, then verify only
// the Forge records while the domain is partially verified.
func TestAccDomainVerification_forgeExample(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	example, err := os.ReadFile("../../../examples/resources/resend_domain_forge/resource.tf")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(example), `"mail.example.com"`) {
		t.Fatal("the example no longer names mail.example.com")
	}
	config := strings.Replace(string(example), `"mail.example.com"`, fmt.Sprintf("%q", name), 1)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    config,
				// The forge_record output changes on refresh (see below).
				ExpectNonEmptyPlan: true,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("resend_domain_verification.forge", tfjsonpath.New("verified_at"), knownvalue.NotNull()),
					expectRequests(http.MethodPost, "/domains/[^/]+/verify", 2),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					// Only the forge_record output changes: the refresh sees
					// the record verified.
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("resend_domain.example", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("resend_domain_verification.example", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("resend_domain_forge.example", plancheck.ResourceActionNoop),
						plancheck.ExpectResourceAction("resend_domain_verification.forge", plancheck.ResourceActionNoop),
					},
				},
			},
			{
				// The refresh sees the Forge record verified.
				Config: config,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("resend_domain_forge.example", tfjsonpath.New("records").AtMapKey("spf_cname").AtMapKey("status"),
						knownvalue.StringExact("verified")),
				},
			},
		},
	})
}

// TestAccDomainVerification_forgeScopeNothingToWaitFor checks that scope =
// ["forge"] with a wait_for that covers no Forge record fails before
// requesting verification, instead of ending at once.
func TestAccDomainVerification_forgeScopeNothingToWaitFor(t *testing.T) {
	acctest.SkipIfReal(t, "Forge cannot be disabled, so it would stay enabled on RESEND_TEST_DOMAIN")
	name := acctest.TestDomain(t)
	domain := domainConfig(name, `  tracking_subdomain = "links"`) + `
resource "resend_domain_forge" "test" {
  domain_id = resend_domain.test.id
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: domain},
			{
				PreConfig: resetRequests,
				Config: domain + `
resource "resend_domain_verification" "test" {
  domain_id = resend_domain_forge.test.domain_id
  wait_for  = ["tracking"]
  scope     = ["forge"]
}
`,
				ExpectError: regexp.MustCompile(`(?s)Nothing to wait for.*wait_for covers none of`),
			},
			{
				PreConfig: func() {
					if n := requestCount(http.MethodPost, "/domains/[^/]+/verify"); n != 0 {
						t.Errorf("verify requests: %d, want 0", n)
					}
				},
				Config: domain,
			},
		},
	})
}

// expectVerifyBodies checks that every POST /domains/{id}/verify the fake
// recorded had the given body ("" for none). It passes against the real API.
func expectVerifyBodies(want string) error {
	if !acctest.UsingFake() {
		return nil
	}
	verifyPath := regexp.MustCompile(`^/domains/[^/]+/verify$`)
	n := 0
	for _, r := range acctest.Fake().Requests() {
		if r.Method != http.MethodPost || !verifyPath.MatchString(r.Path) {
			continue
		}
		n++
		if got := strings.TrimSpace(string(r.Body)); got != want {
			return fmt.Errorf("POST %s body = %q, want %q", r.Path, got, want)
		}
	}
	if n == 0 {
		return fmt.Errorf("no POST /domains/{id}/verify recorded")
	}
	return nil
}
