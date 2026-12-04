package domain_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/terraform"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const domainAddr = "resend_domain.test"

// importIgnore lists the attributes the API never returns, so an import
// leaves them null; see their descriptions.
var importIgnore = []string{"tls", "custom_return_path", "dns_provider"}

// sendingRecords is the records value of a domain with sending enabled and
// nothing else.
var sendingRecords = knownvalue.MapExact(map[string]knownvalue.Check{
	"spf_mx":  knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("MX"), "priority": knownvalue.NotNull()}),
	"spf_txt": knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("TXT"), "priority": knownvalue.Null()}),
	"dkim":    knownvalue.NotNull(),
})

func TestAccDomain_basic(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("region"), knownvalue.StringExact("us-east-1")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("status"), knownvalue.StringExact("not_started")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tls"), knownvalue.StringExact("opportunistic")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("custom_return_path"), knownvalue.StringExact("send")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("open_tracking"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("click_tracking"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.Null()),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("capabilities"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"sending":   knownvalue.StringExact("enabled"),
						"receiving": knownvalue.StringExact("disabled"),
					})),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), sendingRecords),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("extra_records"), knownvalue.MapSizeExact(0)),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

// TestAccDomain_identity checks the resource identity and import by identity,
// which need Terraform 1.12.
func TestAccDomain_identity(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(domainAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(domainAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccDomain_update(t *testing.T) {
	name := acctest.TestDomain(t)
	update := []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate)}
	replace := []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionReplace)}
	empty := []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
			},
			{
				Config: domainConfig(name, `
  open_tracking      = true
  click_tracking     = true
  tls                = "enforced"
  tracking_subdomain = "links"
  capabilities = {
    sending   = "enabled"
    receiving = "enabled"
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: append(update,
						// The new keys are known at plan time; only their values wait for apply.
						plancheck.ExpectUnknownValue(domainAddr, tfjsonpath.New("records").AtMapKey("receiving_mx")),
						plancheck.ExpectUnknownValue(domainAddr, tfjsonpath.New("records").AtMapKey("tracking")),
					),
					PostApplyPostRefresh: empty,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("open_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("click_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tls"), knownvalue.StringExact("enforced")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.StringExact("links")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapPartial(map[string]knownvalue.Check{
						"receiving_mx": knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("MX")}),
						"tracking":     knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("CNAME")}),
					})),
				},
			},
			{
				// Resend never removes a tracking subdomain, so leaving it
				// out of the configuration keeps the current value.
				Config: domainConfig(name, `
  open_tracking  = true
  click_tracking = true
  tls            = "enforced"
  capabilities = {
    sending   = "enabled"
    receiving = "enabled"
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.StringExact("links")),
				},
			},
			{
				// Everything else back to the defaults, set explicitly: false
				// and "disabled" must reach the API. The tracking subdomain
				// changes.
				Config: domainConfig(name, `
  open_tracking      = false
  click_tracking     = false
  tls                = "opportunistic"
  tracking_subdomain = "track"
  capabilities = {
    sending   = "enabled"
    receiving = "disabled"
  }
`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: update, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("open_tracking"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.StringExact("track")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapExact(map[string]knownvalue.Check{
						"spf_mx":   knownvalue.NotNull(),
						"spf_txt":  knownvalue.NotNull(),
						"dkim":     knownvalue.NotNull(),
						"tracking": knownvalue.ObjectPartial(map[string]knownvalue.Check{"name": knownvalue.StringExact("track")}),
					})),
				},
			},
			{
				// A replacement, here for the region, may drop it.
				Config:           domainConfig(name, `  region = "eu-west-1"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.Null()),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), sendingRecords),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("region"), knownvalue.StringExact("eu-west-1")),
				},
			},
			{
				Config:           domainConfig(name, "  region = \"eu-west-1\"\n  custom_return_path = \"outbound\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("custom_return_path"), knownvalue.StringExact("outbound")),
				},
			},
			{
				// A second domain name exists only on the fake.
				SkipFunc:         func() (bool, error) { return !acctest.UsingFake(), nil },
				Config:           domainConfig(acctest.TestDomain(t), "  region = \"eu-west-1\"\n  custom_return_path = \"outbound\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replace, PostApplyPostRefresh: empty},
			},
		},
	})
}

func TestAccDomain_import(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		// Import blocks need Terraform 1.5.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
			},
			{
				ResourceName:            domainAddr,
				ImportState:             true,
				ImportStateKind:         resource.ImportCommandWithID,
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: importIgnore,
			},
			{
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// By domain name, in any case.
				ResourceName:            domainAddr,
				ImportState:             true,
				ImportStateKind:         resource.ImportCommandWithID,
				ImportStateId:           strings.ToUpper(name),
				ImportStateVerify:       true,
				ImportStateVerifyIgnore: importIgnore,
			},
			{
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateId:   name,
			},
		},
	})
}

// TestAccDomain_importTrackingSubdomain checks that a domain imported with a
// tracking subdomain plans no change when the configuration leaves it out.
func TestAccDomain_importTrackingSubdomain(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  tracking_subdomain = "links"`),
			},
			{
				// An import block must plan a no-op.
				Config:          domainConfig(name, ""),
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
		},
	})
}

func TestAccDomain_generateConfig(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  open_tracking = true`),
			},
			{
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccDomain_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the domain behind Terraform's back through the fake")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.DomainsCollection, fakeDomainID(t, name)) {
						t.Fatalf("domain %s not found in the fake", name)
					}
				},
				Config: domainConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccDomain_forEachRecordsSameApply drives resources from records in the
// apply that creates the domain, which only works because the keys are known
// at plan time.
//
// terraform-plugin-testing cannot read back for_each instances (string keys),
// so for_each runs in a plan-only step and the apply uses count over the same
// keys, which needs them known just the same.
func TestAccDomain_forEachRecordsSameApply(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, "") + `
resource "terraform_data" "record" {
  for_each = resend_domain.test.records
  input    = "${each.value.name} ${each.value.type} ${each.value.value}"
}
`,
				PlanOnly:           true,
				ExpectNonEmptyPlan: true,
			},
			{
				Config: domainConfig(name, "") + `
locals {
  record_keys = keys(resend_domain.test.records)
}

resource "terraform_data" "record" {
  count = length(local.record_keys)
  input = "${local.record_keys[count.index]}: ${resend_domain.test.records[local.record_keys[count.index]].name}"
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction("terraform_data.record[0]", plancheck.ResourceActionCreate),
						plancheck.ExpectResourceAction("terraform_data.record[2]", plancheck.ResourceActionCreate),
					},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					// keys() sorts: dkim, spf_mx, spf_txt.
					statecheck.ExpectKnownValue("terraform_data.record[0]", tfjsonpath.New("input"),
						knownvalue.StringRegexp(regexp.MustCompile(`^dkim: \S+`))),
					statecheck.ExpectKnownValue("terraform_data.record[2]", tfjsonpath.New("input"),
						knownvalue.StringRegexp(regexp.MustCompile(`^spf_txt: \S+`))),
				},
			},
		},
	})
}

func TestAccDomain_capabilitiesFalse(t *testing.T) {
	acctest.SkipIfReal(t, "inspects the requests the fake recorded")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  capabilities = { sending = "enabled", receiving = "enabled" }`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapSizeExact(4)),
				},
			},
			{
				PreConfig: func() { acctest.Fake().ResetRequests() },
				Config:    domainConfig(name, `  capabilities = { sending = "enabled", receiving = "disabled" }`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), sendingRecords),
					acctest.CheckFunc(func() error { return expectPatchCapability("receiving", "disabled") }),
				},
			},
		},
	})
}

// expectPatchCapability checks that a recorded PATCH /domains/{id} sent the
// capability with the given value.
func expectPatchCapability(capability, value string) error {
	var bodies []string
	for _, r := range acctest.Fake().Requests() {
		if r.Method != http.MethodPatch || !strings.HasPrefix(r.Path, "/domains/") {
			continue
		}
		var body struct {
			Capabilities map[string]string `json:"capabilities"`
		}
		if err := json.Unmarshal(r.Body, &body); err != nil {
			return fmt.Errorf("PATCH %s: body %q is not JSON: %w", r.Path, r.Body, err)
		}
		if body.Capabilities[capability] == value {
			return nil
		}
		bodies = append(bodies, string(r.Body))
	}
	return fmt.Errorf("no PATCH /domains/{id} sent capabilities.%s = %q; PATCH bodies: %v", capability, value, bodies)
}

// TestAccDomain_capabilitiesRemoved checks that removing the capabilities
// block keeps the current capabilities, as removing other optional settings
// does, and plans no change; and that a capability omitted inside the block
// takes its default.
func TestAccDomain_capabilitiesRemoved(t *testing.T) {
	name := acctest.TestDomain(t)
	empty := []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	caps := func(sending, receiving string) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{
			"sending":   knownvalue.StringExact(sending),
			"receiving": knownvalue.StringExact(receiving),
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  capabilities = { sending = "enabled", receiving = "enabled" }`),
			},
			{
				Config:           domainConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: empty, PostApplyPostRefresh: empty},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("capabilities"), caps("enabled", "enabled")),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapSizeExact(4)),
				},
			},
			{
				// Another change keeps them too.
				Config: domainConfig(name, `  open_tracking = true`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(domainAddr, tfjsonpath.New("capabilities"), caps("enabled", "enabled")),
					},
					PostApplyPostRefresh: empty,
				},
			},
			{
				// An omitted receiving inside the block is disabled.
				Config: domainConfig(name, "  open_tracking = true\n  capabilities = { sending = \"enabled\" }"),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(domainAddr, tfjsonpath.New("capabilities"), caps("enabled", "disabled")),
						plancheck.ExpectUnknownValue(domainAddr, tfjsonpath.New("status")),
					},
					PostApplyPostRefresh: empty,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), sendingRecords),
				},
			},
			{
				Config:           domainConfig(name, `  open_tracking = true`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: empty},
			},
		},
	})
}

func TestAccDomain_mixedCaseName(t *testing.T) {
	name := mixedCase(acctest.TestDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, `  tracking_subdomain = "Links"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					// State keeps the configured spelling; Resend stores it lower-cased.
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("name"), knownvalue.StringExact(name)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("tracking_subdomain"), knownvalue.StringExact("Links")),
				},
			},
		},
	})
}

// mixedCase turns tfacc-abc.example.com into TFACC-ABC.Example.Com.
func mixedCase(name string) string {
	labels := strings.Split(name, ".")
	for i, l := range labels {
		if i == 0 {
			labels[i] = strings.ToUpper(l)
		} else if l != "" {
			labels[i] = strings.ToUpper(l[:1]) + l[1:]
		}
	}
	return strings.Join(labels, ".")
}

// TestAccDomain_rateLimited creates five domains at once (Terraform's default
// parallelism is 10) while the fake rejects every third request with a 429;
// the provider's retries absorb them.
func TestAccDomain_rateLimited(t *testing.T) {
	acctest.SkipIfReal(t, "the fake injects the 429s")
	prefix := acctest.RandomName(t)
	t.Cleanup(func() { acctest.Fake().RateLimitEvery(0) })
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().ResetRequests()
					acctest.Fake().RateLimitEvery(3)
				},
				Config: fmt.Sprintf(`
resource "resend_domain" "test" {
  count = 5
  name  = "%s-${count.index}.example.com"
}
`, prefix),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("resend_domain.test[4]", tfjsonpath.New("id"), knownvalue.NotNull()),
					acctest.CheckFunc(func() error {
						var created int
						for _, d := range acctest.Fake().Collection(fakeresend.DomainsCollection).List() {
							if strings.HasPrefix(d["name"].(string), prefix) {
								created++
							}
						}
						var limited int
						for _, r := range acctest.Fake().Requests() {
							if r.Status == http.StatusTooManyRequests {
								limited++
							}
						}
						if created != 5 || limited == 0 {
							return fmt.Errorf("created %d domains with %d requests rate limited, want 5 despite at least one 429", created, limited)
						}
						return nil
					}),
				},
			},
		},
	})
}

func TestAccDomain_quotaFailsFast(t *testing.T) {
	acctest.SkipIfReal(t, "the fake injects the quota error")
	acctest.Fake().ResetRequests()
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext(http.MethodPost, "/domains", http.StatusTooManyRequests, nil,
						`{"statusCode":429,"name":"daily_quota_exceeded","message":"You have reached your daily email sending quota."}`)
				},
				Config:      domainConfig(name, ""),
				ExpectError: regexp.MustCompile("daily sending quota"),
			},
			{
				// The quota error was not retried, and the next apply works.
				PreConfig: func() {
					if n := countRequests(http.MethodPost, "/domains"); n != 1 {
						t.Errorf("recorded %d POST /domains requests, want exactly 1 (a quota 429 must not be retried)", n)
					}
				},
				Config: domainConfig(name, ""),
			},
		},
	})
}

// countRequests counts the recorded requests with this method and exact path.
func countRequests(method, path string) int {
	n := 0
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

// fakeDomainID returns the fake's ID for the domain with this name.
func fakeDomainID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.DomainsCollection).Find(func(d map[string]any) bool {
		return d["name"] == strings.ToLower(name)
	})
	if !ok {
		t.Fatalf("domain %s not found in the fake", name)
	}
	return id
}

// TestAccDomain_recordMissingOnRead checks that a refresh survives the API
// no longer returning a record the provider's key rules expect: it warns and
// leaves the key out, rather than failing every plan and destroy.
func TestAccDomain_recordMissingOnRead(t *testing.T) {
	acctest.SkipIfReal(t, "the fake drops the record")
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, ""),
			},
			{
				PreConfig: func() {
					if !acctest.Fake().OmitDomainRecords(fakeDomainID(t, name), "DKIM") {
						t.Fatal("domain vanished from the fake")
					}
				},
				Config: domainConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapExact(map[string]knownvalue.Check{
						"spf_mx":  knownvalue.NotNull(),
						"spf_txt": knownvalue.NotNull(),
					})),
				},
			},
		},
	})
}

// TestAccDomain_trackingOmitted checks that a GET without open_tracking and
// click_tracking keeps the values Terraform knows, rather than reading them
// as false and planning a change, and that an import then leaves them null.
func TestAccDomain_trackingOmitted(t *testing.T) {
	acctest.SkipIfReal(t, "the fake leaves the tracking flags out")
	name := acctest.TestDomain(t)
	tracking := `
  open_tracking  = true
  click_tracking = true
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: domainConfig(name, tracking),
			},
			{
				// Read: no drift.
				PreConfig: func() {
					if !acctest.Fake().OmitDomainTracking(fakeDomainID(t, name)) {
						t.Fatal("domain vanished from the fake")
					}
				},
				Config: domainConfig(name, tracking),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("open_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("click_tracking"), knownvalue.Bool(true)),
				},
			},
			{
				// Update's read-back keeps the planned values too.
				Config: domainConfig(name, tracking+`  tracking_subdomain = "links"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("open_tracking"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("click_tracking"), knownvalue.Bool(true)),
				},
			},
			{
				// Nothing to keep after an import: both are null.
				ResourceName:    domainAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateCheck: func(states []*terraform.InstanceState) error {
					if len(states) != 1 {
						return fmt.Errorf("imported %d resources, want 1", len(states))
					}
					for _, k := range []string{"open_tracking", "click_tracking"} {
						if v, ok := states[0].Attributes[k]; ok && v != "" {
							return fmt.Errorf("imported %s = %q, want null", k, v)
						}
					}
					return nil
				},
			},
		},
	})
}

// TestAccDomain_trackingCAA checks that a record outside the planned keys
// goes to extra_records, on create and on refresh, without disturbing records.
func TestAccDomain_trackingCAA(t *testing.T) {
	acctest.SkipIfReal(t, "the fake adds the CAA record on request")
	name := acctest.TestDomain(t)
	t.Cleanup(func() { acctest.Fake().EmitTrackingCAA(false) })
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { acctest.Fake().EmitTrackingCAA(true) },
				Config:    domainConfig(name, `  tracking_subdomain = "links"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("records"), knownvalue.MapExact(map[string]knownvalue.Check{
						"spf_mx":   knownvalue.NotNull(),
						"spf_txt":  knownvalue.NotNull(),
						"dkim":     knownvalue.NotNull(),
						"tracking": knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("CNAME")}),
					})),
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("extra_records"), knownvalue.MapExact(map[string]knownvalue.Check{
						"tracking_caa": knownvalue.ObjectPartial(map[string]knownvalue.Check{"type": knownvalue.StringExact("CAA")}),
					})),
				},
			},
		},
	})
}

// TestAccDomain_customReturnPathCase checks that custom_return_path is sent
// in lower case and that a change of case alone does not replace the domain.
func TestAccDomain_customReturnPathCase(t *testing.T) {
	name := acctest.TestDomain(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    domainConfig(name, `  custom_return_path = "Outbound"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("custom_return_path"), knownvalue.StringExact("Outbound")),
					acctest.CheckFunc(func() error {
						if !acctest.UsingFake() {
							return nil
						}
						for _, r := range acctest.Fake().Requests() {
							if r.Method == http.MethodPost && r.Path == "/domains" {
								var body struct {
									CustomReturnPath string `json:"custom_return_path"`
								}
								if err := json.Unmarshal(r.Body, &body); err != nil {
									return err
								}
								if body.CustomReturnPath != "outbound" {
									return fmt.Errorf("POST /domains sent custom_return_path %q, want \"outbound\"", body.CustomReturnPath)
								}
								return nil
							}
						}
						return fmt.Errorf("no POST /domains recorded")
					}),
				},
			},
			{
				// Like name, a change of case is recorded in state alone.
				PreConfig: resetRequests,
				Config:    domainConfig(name, `  custom_return_path = "outbound"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(domainAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(domainAddr, tfjsonpath.New("custom_return_path"), knownvalue.StringExact("outbound")),
					expectRequests(http.MethodPatch, "/domains/.*", 0),
				},
			},
		},
	})
}

// TestAccDomain_customReturnPathInvalid checks that custom_return_path must
// be a subdomain name.
func TestAccDomain_customReturnPathInvalid(t *testing.T) {
	name := acctest.TestDomain(t)
	var steps []resource.TestStep
	for _, v := range []string{"", "bad_label", "-send", "send-", "send..mail", "send.", strings.Repeat("a", 64)} {
		steps = append(steps, resource.TestStep{
			Config:      domainConfig(name, fmt.Sprintf("  custom_return_path = %q", v)),
			PlanOnly:    true,
			ExpectError: regexp.MustCompile(`(?s)custom_return_path.*subdomain`),
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
	})
}
