package inbox_test

import (
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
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

func TestAccInbox_basic(t *testing.T) {
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("email_address"), str(address)),
					// The name defaults to the address.
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str(address)),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), knownvalue.Null()),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("forwarding"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("receiving_address"), knownvalue.Null()),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("domain_id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: inboxConfig(address, ""), PlanOnly: true},
		},
	})
}

func TestAccInbox_identity(t *testing.T) {
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(inboxAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(inboxAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    inboxAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccInbox_forwarding(t *testing.T) {
	address := testAddress(t, testDomain(t))
	differentID := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(address, "  forwarding = true"),
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("forwarding"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("receiving_address"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// Leaving forwarding out keeps it.
				Config:           inboxConfig(address, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
			},
			{
				// Forwarding can only be chosen when the inbox is created.
				Config:           inboxConfig(address, "  forwarding = false"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(inboxAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("forwarding"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("receiving_address"), knownvalue.Null()),
				},
			},
			{
				// A null receiving_address in state is not carried into the
				// replacement, which gets one.
				Config:           inboxConfig(address, "  forwarding = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(inboxAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("receiving_address"), knownvalue.NotNull()),
				},
			},
		},
	})
}

func TestAccInbox_update(t *testing.T) {
	domain := testDomain(t)
	address, other := testAddress(t, domain), testAddress(t, domain)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	differentID := statecheck.CompareValue(compare.ValuesDiffer())
	update := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{
				// An in-place update keeps the null receiving_address known.
				PreApply: append(updateAction(inboxAddr),
					plancheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("receiving_address"), knownvalue.Null())),
				PostApplyPostRefresh: emptyPlan,
			},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(address, "  name = \"Support\"\n  from_name = \"Team\""),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str("Support")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), str("Team")),
				},
			},
			update(inboxConfig(address, "  name = \"Help desk\"\n  from_name = \"Team\""),
				statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str("Help desk"))),
			update(inboxConfig(address, "  name = \"Help desk\"\n  from_name = \"Help team\""),
				statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), str("Help team"))),
			{
				// Removing from_name clears it; removing name keeps it.
				PreConfig:        resetRequests,
				Config:           inboxConfig(address, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(inboxAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), knownvalue.Null()),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str("Help desk")),
					acctest.CheckFunc(func() error {
						if !acctest.UsingFake() {
							return nil
						}
						if body, _ := lastRequestBody("PATCH", "/inboxes/[^/]+"); strings.TrimSpace(body) != `{"from_name":""}` {
							return fmt.Errorf("PATCH body = %s, want only an empty from_name", body)
						}
						return nil
					}),
				},
			},
			{
				// Another address is another inbox.
				Config:           inboxConfig(other, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(inboxAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					// A new inbox is named after its own address again.
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str(other)),
					acctest.CheckFunc(func() error {
						if acctest.UsingFake() && countInboxes(address) != 0 {
							return fmt.Errorf("the old inbox %s was not removed", address)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccInbox_mixedCase checks that an address Resend lower-cases is kept as
// written, with an empty plan, and that changing only its case updates in
// place, makes no request that writes, and does not replace the inbox.
func TestAccInbox_mixedCase(t *testing.T) {
	address := testAddress(t, testDomain(t))
	i := strings.Index(address, "@")
	mixed := strings.ToUpper(address[:i]) + address[i:]
	sameID := statecheck.CompareValue(compare.ValuesSame())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: inboxConfig(mixed, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("email_address"), str(mixed)),
					// The default name is the address as Resend has it.
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str(address)),
					acctest.CheckFunc(func() error {
						if acctest.UsingFake() && countInboxes(address) != 1 {
							return fmt.Errorf("the fake has no inbox %s", address)
						}
						return nil
					}),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: inboxConfig(mixed, ""), PlanOnly: true},
			{
				PreConfig:        resetRequests,
				Config:           inboxConfig(address, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(inboxAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(inboxAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("email_address"), str(address)),
					expectRequests("PATCH", "/inboxes/[^/]+", 0),
				},
			},
		},
	})
}

func TestAccInbox_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig("not-an-email", ""), ExpectError: regexp.MustCompile(`(?s)must\s+be\s+an\s+email\s+address`)},
			{Config: inboxConfig("a@example.com", `  name = "  "`), ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+blank`)},
			{Config: inboxConfig("a@example.com", `  name = "`+strings.Repeat("n", 65)+`"`), ExpectError: regexp.MustCompile(`(?s)length\s+must\s+be\s+between\s+1\s+and\s+64`)},
			{Config: inboxConfig("a@example.com", `  from_name = "`+strings.Repeat("n", 79)+`"`), ExpectError: regexp.MustCompile(`(?s)length\s+must\s+be\s+between\s+1\s+and\s+78`)},
			{Config: inboxConfig("a@example.com", `  from_name = "Team <a@example.com>"`), ExpectError: regexp.MustCompile(`(?s)must\s+be\s+a\s+plain\s+name`)},
		},
	})
}

func TestAccInbox_import(t *testing.T) {
	address := testAddress(t, testDomain(t))
	cfg := inboxConfig(address, "  name = \"Support\"\n  from_name = \"Team\"\n  forwarding = true")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      inboxAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    inboxAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// By address, as the natural key.
				ResourceName:      inboxAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateId:     strings.ToUpper(address),
				ImportStateVerify: true,
			},
			{
				ResourceName:    inboxAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateId:   address,
			},
			{
				ResourceName:    inboxAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "nobody-" + address,
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccInbox_generateConfig(t *testing.T) {
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "  from_name = \"Team\"")},
			{
				ResourceName:    inboxAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccInbox_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the inbox behind Terraform's back through the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.InboxesCollection, fakeInboxID(t, address)) {
						t.Fatalf("inbox %s not found in the fake", address)
					}
				},
				Config: inboxConfig(address, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(inboxAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccInbox_dashboardEdit checks that a rename outside Terraform shows up
// as drift and is reverted.
func TestAccInbox_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "edits the inbox directly in the fake")
	address := testAddress(t, testDomain(t))
	cfg := inboxConfig(address, "  name = \"Mine\"")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					acctest.Fake().Patch(fakeresend.InboxesCollection, fakeInboxID(t, address), map[string]any{"name": "Theirs", "from_name": "Them"})
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             updateAction(inboxAddr),
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str("Mine")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), knownvalue.Null()),
				},
			},
		},
	})
}

// seedInbox adds an inbox for address to the fake, as if made elsewhere.
func seedInbox(t *testing.T, address string) {
	t.Helper()
	id := acctest.Fake().Collection(fakeresend.InboxesCollection).Create(map[string]any{
		"name": "Theirs", "email_address": strings.ToLower(address), "domain_id": "d", "receiving_address": nil,
		"from_name": nil, "unread": float64(0), "drafts": float64(0), "last_received": nil,
		"created_at": "2026-01-01 00:00:00+00", "updated_at": "2026-01-01 00:00:00+00",
		"agent": map[string]any{"instructions": nil, "tone": nil, "actions": []any{}},
	})
	t.Cleanup(func() { acctest.Fake().Delete(fakeresend.InboxesCollection, id) })
}

// TestAccInbox_refusesExisting checks that creating an inbox for an address
// that already has one, however its case is written, is an error that points
// at import, and that the existing inbox is left alone.
func TestAccInbox_refusesExisting(t *testing.T) {
	acctest.SkipIfReal(t, "seeds an inbox through the fake")
	for name, mixed := range map[string]bool{"lower": false, "mixed": true} {
		t.Run(name, func(t *testing.T) {
			address := testAddress(t, testDomain(t))
			written := address
			if mixed {
				written = strings.ToUpper(address)
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				CheckDestroy: func(*terraform.State) error {
					if n := countInboxes(address); n != 1 {
						return fmt.Errorf("%d inboxes for %s, want the 1 that existed", n, address)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						PreConfig:   func() { seedInbox(t, address) },
						Config:      inboxConfig(written, ""),
						ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+inbox.*terraform\s+import`),
					},
				},
			})
		})
	}
}

// TestAccInbox_refusesExistingOnRace checks that an inbox made between the
// existence check and the create is not taken over: the create's conflict is
// reported the same way.
func TestAccInbox_refusesExistingOnRace(t *testing.T) {
	acctest.SkipIfReal(t, "seeds an inbox and injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if n := countInboxes(address); n != 1 {
				return fmt.Errorf("%d inboxes for %s, want the 1 that existed", n, address)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					seedInbox(t, address)
					// The check finds nothing; the POST then meets the inbox.
					acctest.Fake().FailNext("GET", "/inboxes/", 404, nil, `{"statusCode":404,"name":"not_found","message":"Inbox not found"}`)
				},
				Config:      inboxConfig(address, ""),
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+inbox.*terraform\s+import`),
			},
		},
	})
}

// TestAccInbox_existenceCheckFails checks that an error other than not-found
// from the check before creating aborts the create: nothing is made.
func TestAccInbox_existenceCheckFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/inboxes/", 422, nil, failBody)
					resetRequests()
				},
				Config:      inboxConfig(address, ""),
				ExpectError: regexp.MustCompile(`Checking whether the inbox exists`),
			},
			{
				Config: inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						for _, r := range acctest.Fake().Requests() {
							if r.Method == "POST" && r.Path == "/inboxes" && r.Status == 422 {
								return fmt.Errorf("unexpected rejected POST")
							}
						}
						if n := countInboxes(address); n != 1 {
							return fmt.Errorf("%d inboxes, want 1 from the second step only", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccInbox_createReadBackFails checks that when reading a new inbox back
// fails, the apply errors, the inbox is saved to state and tainted, and the
// next apply replaces it: the account ends with one inbox for the address.
func TestAccInbox_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	cfg := inboxConfig(address, "  name = \"Support\"")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					// The check before creating also reads; fail the read after the create.
					acctest.Fake().FailAfter("POST", "/inboxes", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new inbox`),
			},
			{
				PreConfig: func() {
					if n := countInboxes(address); n != 1 {
						t.Fatalf("%d inboxes after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(inboxAddr)},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countInboxes(address); n != 1 {
							return fmt.Errorf("%d inboxes for the address, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccInbox_updateReadBackFails checks that when reading an inbox back
// after an update fails, the apply errors but state holds the new values, so
// the next plan is empty.
func TestAccInbox_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	after := inboxConfig(address, "  name = \"Help desk\"\n  from_name = \"Team\"")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "  name = \"Support\"")},
			{
				PreConfig: func() {
					// The refresh before the apply reads the inbox too; fail the
					// read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/inboxes/", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading inbox after update`),
			},
			{
				Config:           after,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("name"), str("Help desk")),
					statecheck.ExpectKnownValue(inboxAddr, tfjsonpath.New("from_name"), str("Team")),
				},
			},
		},
	})
}

// TestAccInbox_specialCharactersInAddress checks that the existence check
// before create escapes the address it puts in the URL path.
func TestAccInbox_specialCharactersInAddress(t *testing.T) {
	acctest.SkipIfReal(t, "seeds an inbox through the fake")
	for name, char := range map[string]string{"percent": "%", "question": "?", "hash": "#", "plus": "+", "slash": "/"} {
		t.Run(name, func(t *testing.T) {
			domain := testDomain(t)
			address := acctest.RandomName(t) + char + "x@" + domain
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						PreConfig:   func() { seedInbox(t, address) },
						Config:      inboxConfig(address, ""),
						ExpectError: regexp.MustCompile(`(?s)already\s+has\s+an\s+inbox.*terraform\s+import`),
					},
				},
			})
		})
	}
}
