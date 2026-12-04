package suppression_test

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

const suppressionAddr = "resend_suppression.test"

var (
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(suppressionAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func TestAccSuppression_basic(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("email"), str(email)),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("origin"), str("manual")),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("source_id"), knownvalue.Null()),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: suppressionConfig(email), PlanOnly: true},
		},
	})
}

func TestAccSuppression_identity(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(suppressionAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(suppressionAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    suppressionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccSuppression_replace checks that changing the email, the only
// argument, replaces the suppression: there is no in-place update.
func TestAccSuppression_replace(t *testing.T) {
	email, other := testEmail(t), testEmail(t)
	differentID := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email),
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(suppressionAddr, tfjsonpath.New("id")),
				},
			},
			{
				Config:           suppressionConfig(other),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(suppressionAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("email"), str(other)),
					acctest.CheckFunc(func() error {
						if acctest.UsingFake() && countSuppressions(email) != 0 {
							return fmt.Errorf("the old suppression %s was not removed", email)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccSuppression_mixedCase checks that an email Resend lower-cases is
// kept as written, with an empty plan, and that changing only its case updates
// in place without replacing the suppression.
func TestAccSuppression_mixedCase(t *testing.T) {
	email := testEmail(t)
	mixed := strings.ToUpper(email[:1]) + email[1:len(email)-len("example.com")] + "Example.COM"
	sameID := statecheck.CompareValue(compare.ValuesSame())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(mixed),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(suppressionAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("email"), str(mixed)),
					acctest.CheckFunc(func() error {
						if acctest.UsingFake() && countSuppressions(email) != 1 {
							return fmt.Errorf("the fake has no suppression %s", email)
						}
						return nil
					}),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: suppressionConfig(mixed), PlanOnly: true},
			// The same address written in lower case is an in-place change
			// that does not touch the API or replace the suppression.
			{
				Config: suppressionConfig(email),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(suppressionAddr, plancheck.ResourceActionUpdate)},
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(suppressionAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(suppressionAddr, tfjsonpath.New("email"), str(email)),
				},
			},
		},
	})
}

func TestAccSuppression_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      suppressionConfig("not-an-email"),
				ExpectError: regexp.MustCompile(`(?s)must\s+be\s+an\s+email\s+address`),
			},
		},
	})
}

func TestAccSuppression_import(t *testing.T) {
	email := testEmail(t)
	cfg := suppressionConfig(email)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      suppressionAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    suppressionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// By email, as the natural key.
				ResourceName:      suppressionAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateId:     strings.ToUpper(email),
				ImportStateVerify: true,
			},
			{
				ResourceName:    suppressionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateId:   email,
			},
			{
				ResourceName:    suppressionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "nobody-" + email,
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccSuppression_generateConfig(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: suppressionConfig(email)},
			{
				ResourceName:    suppressionAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccSuppression_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the suppression behind Terraform's back through the fake")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: suppressionConfig(email)},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.SuppressionsCollection, fakeSuppressionID(t, email)) {
						t.Fatalf("suppression %s not found in the fake", email)
					}
				},
				Config: suppressionConfig(email),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(suppressionAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccSuppression_refusesExisting checks that creating a suppression for
// an address that is already suppressed, whatever its origin, is an error that
// points at import, and that the existing suppression is left alone.
func TestAccSuppression_refusesExisting(t *testing.T) {
	acctest.SkipIfReal(t, "seeds suppressions through the fake")
	for _, origin := range []string{"bounce", "manual"} {
		t.Run(origin, func(t *testing.T) {
			email := testEmail(t)
			var seededID string
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				CheckDestroy: func(*terraform.State) error {
					if n := countSuppressions(email); n != 1 {
						return fmt.Errorf("%d suppressions for %s, want the 1 that existed", n, email)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						PreConfig: func() {
							seededID = acctest.Fake().Collection(fakeresend.SuppressionsCollection).Create(map[string]any{
								"email": email, "origin": origin, "source_id": nil, "created_at": "2026-01-01 00:00:00+00",
							})
							t.Cleanup(func() { acctest.Fake().Delete(fakeresend.SuppressionsCollection, seededID) })
						},
						Config:      suppressionConfig(email),
						ExpectError: regexp.MustCompile(`(?s)already\s+suppressed\s+\(origin\s+` + origin + `.*terraform\s+import`),
					},
				},
			})
		})
	}
}

// TestAccSuppression_createReadBackFails checks that when reading a new
// suppression back fails, the apply errors, the suppression is saved to state
// and tainted, and the next apply replaces it: the account ends with one
// suppression for the address.
func TestAccSuppression_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email := testEmail(t)
	cfg := suppressionConfig(email)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					// The check before adding also reads; fail the read after the add.
					acctest.Fake().FailAfter("POST", "/suppressions", "GET", "/suppressions/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new suppression`),
			},
			{
				PreConfig: func() {
					if n := countSuppressions(email); n != 1 {
						t.Fatalf("%d suppressions after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countSuppressions(email); n != 1 {
							return fmt.Errorf("%d suppressions for the address, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}
