package contactproperty_test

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

const propAddr = "resend_contact_property.test"

var (
	updateAction  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(propAddr, plancheck.ResourceActionUpdate)}
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(propAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func TestAccContactProperty_basic(t *testing.T) {
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "string", `  fallback_value = "friend"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("key"), str(key)),
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("type"), str("string")),
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), str("friend")),
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccContactProperty_minimal checks that a property without a fallback has
// no perpetual diff.
func TestAccContactProperty_minimal(t *testing.T) {
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "number", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), knownvalue.Null()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: propertyConfig(key, "number", ""), PlanOnly: true},
		},
	})
}

// TestAccContactProperty_numberFallback checks that number fallbacks, which
// the API returns as JSON numbers, round-trip without a diff, whole or not.
func TestAccContactProperty_numberFallback(t *testing.T) {
	key := randomKey(t)
	cfg := func(v string) string { return propertyConfig(key, "number", "  fallback_value = "+v) }
	number := func(v float64) []statecheck.StateCheck {
		return []statecheck.StateCheck{statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), knownvalue.Float64Exact(v))}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("42"), ConfigStateChecks: number(42), ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan}},
			{Config: cfg("42"), PlanOnly: true},
			{Config: cfg("0.1"), ConfigStateChecks: number(0.1), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan}},
			{Config: cfg("-3.5"), ConfigStateChecks: number(-3.5), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan}},
			{Config: cfg("0"), ConfigStateChecks: number(0), ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan}},
			{Config: cfg("0"), PlanOnly: true},
		},
	})
}

// TestAccContactProperty_numericStringIsString checks that a string fallback
// that looks like a number stays a string.
func TestAccContactProperty_numericStringIsString(t *testing.T) {
	key := randomKey(t)
	cfg := propertyConfig(key, "string", `  fallback_value = "007"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            cfg,
				ConfigStateChecks: []statecheck.StateCheck{statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), str("007"))},
				ConfigPlanChecks:  resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccContactProperty_identity(t *testing.T) {
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "string", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentityValueMatchesState(propAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    propAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccContactProperty_update(t *testing.T) {
	key := randomKey(t)
	other := randomKey(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(propAddr, tfjsonpath.New("id")),
			}, checks...),
		}
	}
	fallback := func(c knownvalue.Check) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), c)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            propertyConfig(key, "string", ""),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(propAddr, tfjsonpath.New("id"))},
			},
			step(propertyConfig(key, "string", `  fallback_value = "one"`), fallback(str("one"))),
			step(propertyConfig(key, "string", `  fallback_value = "two"`), fallback(str("two"))),
			// Removing the fallback clears it, in place.
			{
				PreConfig: func() {
					if acctest.UsingFake() {
						acctest.Fake().ResetRequests()
					}
				},
				Config:           propertyConfig(key, "string", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(propAddr, tfjsonpath.New("id")),
					fallback(knownvalue.Null()),
					acctest.CheckFunc(func() error {
						if !acctest.UsingFake() {
							return nil
						}
						for _, r := range acctest.Fake().Requests() {
							if r.Method == "PATCH" {
								if !strings.Contains(string(r.Body), `"fallback_value":null`) {
									return fmt.Errorf("PATCH body %s does not send an explicit null", r.Body)
								}
								return nil
							}
						}
						return fmt.Errorf("no PATCH was sent")
					}),
				},
			},
			// key and type cannot be changed: a new property each.
			{
				Config:           propertyConfig(other, "string", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("key"), str(other)),
				},
			},
			{
				Config:           propertyConfig(other, "number", `  fallback_value = 5`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("type"), str("number")),
					fallback(knownvalue.Float64Exact(5)),
				},
			},
		},
	})
}

// TestAccContactProperty_fallbackTypeMismatch checks that a fallback that does
// not match the type is rejected when the configuration is validated.
func TestAccContactProperty_fallbackTypeMismatch(t *testing.T) {
	key := randomKey(t)
	mismatch := regexp.MustCompile(`(?s)Fallback value does not match the property type`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: propertyConfig(key, "string", `  fallback_value = 5`), ExpectError: mismatch},
			{Config: propertyConfig(key, "number", `  fallback_value = "5"`), ExpectError: mismatch},
			{
				Config:      propertyConfig(key, "number", `  fallback_value = true`),
				ExpectError: regexp.MustCompile(`(?s)must be a string or a number`),
			},
			{
				Config:      propertyConfig(key, "string", `  fallback_value = ["a"]`),
				ExpectError: regexp.MustCompile(`(?s)must be a string or a number`),
			},
			{
				// A type that is not known until apply is checked then, when
				// the configuration is validated again.
				Config: `
resource "terraform_data" "type" {
  input = "number"
}

resource "resend_contact_property" "test" {
  key            = "` + key + `"
  type           = terraform_data.type.output
  fallback_value = "5"
}
`,
				ExpectError: mismatch,
			},
		},
	})
}

func TestAccContactProperty_validation(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: propertyConfig("has space", "string", ""), ExpectError: regexp.MustCompile(`(?s)key.*must match`)},
			{Config: propertyConfig("has-hyphen", "string", ""), ExpectError: regexp.MustCompile(`(?s)key.*must match`)},
			{Config: propertyConfig("", "string", ""), ExpectError: regexp.MustCompile(`(?s)key.*must match`)},
			{Config: propertyConfig(strings.Repeat("a", 51), "string", ""), ExpectError: regexp.MustCompile(`(?s)key.*must match`)},
			{Config: propertyConfig("ok_key", "boolean", ""), ExpectError: regexp.MustCompile(`type value must be one of`)},
		},
	})
}

func TestAccContactProperty_import(t *testing.T) {
	key := randomKey(t)
	cfg := propertyConfig(key, "number", `  fallback_value = 12.5`)
	keyID := func(*terraform.State) (string, error) { return key, nil }
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      propAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    propAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				// The key is a natural key.
				ResourceName:      propAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: keyID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      propAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: keyID,
			},
			{
				ResourceName:    propAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "tfacc_no_such_property",
				ExpectError:     regexp.MustCompile(`not found`),
			},
			{
				ResourceName:    propAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccContactProperty_generateConfig(t *testing.T) {
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: propertyConfig(key, "string", `  fallback_value = "friend"`)},
			{
				ResourceName:    propAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccContactProperty_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the property behind Terraform's back through the fake")
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: propertyConfig(key, "string", "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.ContactPropertiesCollection, fakePropertyID(t, key)) {
						t.Fatalf("contact property %s not found in the fake", key)
					}
				},
				Config: propertyConfig(key, "string", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(propAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccContactProperty_dashboardEdit checks that a fallback changed outside
// Terraform shows up as drift and is reverted.
func TestAccContactProperty_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "edits the property directly in the fake")
	key := randomKey(t)
	cfg := propertyConfig(key, "number", `  fallback_value = 1`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					acctest.Fake().Patch(fakeresend.ContactPropertiesCollection, fakePropertyID(t, key), map[string]any{"fallback_value": float64(2)})
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             updateAction,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), knownvalue.Float64Exact(1)),
				},
			},
		},
	})
}

// TestAccContactProperty_createReadBackFails checks that when reading a new
// property back fails, the apply errors, the property is saved to state and
// tainted, and the next apply replaces it: the account ends with one property.
func TestAccContactProperty_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	key := randomKey(t)
	cfg := propertyConfig(key, "string", `  fallback_value = "friend"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/contact-properties/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new contact property`),
			},
			{
				PreConfig: func() {
					if n := countProperties(key); n != 1 {
						t.Fatalf("%d properties after the failed create, want the 1 that was created", n)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: replaceAction,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countProperties(key); n != 1 {
							return fmt.Errorf("%d properties with the key, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccContactProperty_updateReadBackFails checks that when reading a
// property back after an update fails, the apply errors but state holds the
// new fallback, so the next plan is empty.
func TestAccContactProperty_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	key := randomKey(t)
	before := propertyConfig(key, "number", `  fallback_value = 1`)
	after := propertyConfig(key, "number", `  fallback_value = 2`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: before},
			{
				PreConfig: func() {
					// The refresh before the apply reads the property too; fail
					// the read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/contact-properties/", "GET", "/contact-properties/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading contact property after update`),
			},
			{
				Config: after,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(propAddr, tfjsonpath.New("fallback_value"), knownvalue.Float64Exact(2)),
				},
			},
		},
	})
}
