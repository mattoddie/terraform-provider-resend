package contact_test

import (
	"fmt"
	"math/big"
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

var (
	contactUpdate  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(contactAddr, plancheck.ResourceActionUpdate)}
	contactReplace = []plancheck.PlanCheck{plancheck.ExpectResourceAction(contactAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan      = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func num(s string) knownvalue.Check {
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		panic(err)
	}
	return knownvalue.NumberExact(f)
}

func TestAccContact_basic(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: contactConfig(email, `
  first_name = "Ada"
  last_name  = "Lovelace"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("email"), str(email)),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), str("Ada")),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("last_name"), str("Lovelace")),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("unsubscribed"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.Null()),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccContact_identity(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: contactConfig(email, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(contactAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(contactAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    contactAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccContact_mixedCaseEmail checks that an email Resend lower-cases is
// kept as written, with an empty plan.
func TestAccContact_mixedCaseEmail(t *testing.T) {
	email := testEmail(t)
	mixed := strings.ToUpper(email[:1]) + email[1:len(email)-len("example.com")] + "Example.COM"
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: contactConfig(mixed, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("email"), str(mixed)),
					acctest.CheckFunc(func() error {
						if acctest.UsingFake() && countContacts(email) != 1 {
							return fmt.Errorf("the fake has no contact %s", email)
						}
						return nil
					}),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: contactConfig(mixed, ""), PlanOnly: true},
		},
	})
}

// TestAccContact_properties checks that a string and a number property round
// trip with an empty plan, including a decimal kept as written.
func TestAccContact_properties(t *testing.T) {
	email, prefix := testEmail(t), propertyPrefix(t)
	cfg := propertiesConfig(prefix) + contactConfig(email, `
  properties = {
    (resend_contact_property.city.key) = "London"
    (resend_contact_property.age.key)  = 36.50
  }`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						prefix + "_city": str("London"),
						prefix + "_age":  num("36.5"),
					})),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

// TestAccContact_propertiesMap checks that properties given as a map (here
// of strings) keep their map type.
func TestAccContact_propertiesMap(t *testing.T) {
	email, prefix := testEmail(t), propertyPrefix(t)
	cfg := propertiesConfig(prefix) + contactConfig(email, `
  properties = tomap({
    (resend_contact_property.city.key) = "Paris"
  })`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.MapExact(map[string]knownvalue.Check{
						prefix + "_city": str("Paris"),
					})),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccContact_propertiesValidation(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      contactConfig(email, `  properties = { vip = true }`),
				ExpectError: regexp.MustCompile(`must be a string or a number, got a bool`),
			},
			{
				Config:      contactConfig(email, `  properties = ["a"]`),
				ExpectError: regexp.MustCompile(`must be an object`),
			},
			{
				Config:      contactConfig(email, `  properties = { tags = ["a"] }`),
				ExpectError: regexp.MustCompile(`must be a string or a number, got a list`),
			},
			{
				Config:      contactConfig("not-an-email", ""),
				ExpectError: regexp.MustCompile(`must be an email address`),
			},
		},
	})
}

func TestAccContact_update(t *testing.T) {
	renamed, prefix := testEmail(t), propertyPrefix(t)
	props := propertiesConfig(prefix)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:           props + cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: contactUpdate, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(contactAddr, tfjsonpath.New("id")),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            props + contactConfig(renamed, `  first_name = "Ada"`),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(contactAddr, tfjsonpath.New("id"))},
			},
			step(contactConfig(renamed, `
  first_name   = "Grace"
  last_name    = "Hopper"
  unsubscribed = true`),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), str("Grace")),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("last_name"), str("Hopper")),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("unsubscribed"), knownvalue.Bool(true))),
			// Removing names clears them; unsubscribed is set explicitly back.
			step(contactConfig(renamed, `  unsubscribed = false`),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), knownvalue.Null()),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("last_name"), knownvalue.Null()),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("unsubscribed"), knownvalue.Bool(false))),
			step(contactConfig(renamed, `
  unsubscribed = false
  properties = {
    (resend_contact_property.city.key) = "London"
    (resend_contact_property.age.key)  = 36
  }`),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					prefix + "_city": str("London"),
					prefix + "_age":  num("36"),
				}))),
			// Changing one property and dropping another removes it.
			step(contactConfig(renamed, `
  unsubscribed = false
  properties = {
    (resend_contact_property.age.key) = 37
  }`),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.ObjectExact(map[string]knownvalue.Check{
					prefix + "_age": num("37"),
				}))),
			// Removing properties altogether stops managing them; the
			// contact keeps its values.
			step(contactConfig(renamed, `  unsubscribed = false`),
				statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.Null()),
				acctest.CheckFunc(func() error {
					if !acctest.UsingFake() {
						return nil
					}
					return fakeHasProperty(t, renamed, prefix+"_age", float64(37))
				})),
		},
	})
}

// fakeHasProperty reports an error unless the fake's contact with the email
// has the property key set to want.
func fakeHasProperty(t *testing.T, email, key string, want any) error {
	t.Helper()
	c, _ := acctest.Fake().Collection(fakeresend.ContactsCollection).Get(fakeContactID(t, email))
	props, _ := c["properties"].(map[string]any)
	if props[key] != want {
		return fmt.Errorf("property %s = %v, want %v (properties %v)", key, props[key], want, props)
	}
	return nil
}

// TestAccContact_importWithoutProperties checks that a contact imported
// with every property in state, then applied with a configuration that
// omits properties, keeps its properties.
func TestAccContact_importWithoutProperties(t *testing.T) {
	acctest.SkipIfReal(t, "seeds the contact to import in the fake")
	email := testEmail(t)
	cfg := contactConfig(email, `  first_name = "Theirs"`)
	var id string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					id = acctest.Fake().Collection(fakeresend.ContactsCollection).Create(map[string]any{
						"email": email, "first_name": "Theirs", "last_name": nil, "unsubscribed": false,
						"properties": map[string]any{"plan": "pro"}, "created_at": "2026-01-01 00:00:00+00",
					})
				},
				Config:             cfg,
				ResourceName:       contactAddr,
				ImportState:        true,
				ImportStateKind:    resource.ImportCommandWithID,
				ImportStateIdFunc:  func(*terraform.State) (string, error) { return id, nil },
				ImportStatePersist: true,
			},
			{
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             contactUpdate,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.Null()),
					acctest.CheckFunc(func() error { return fakeHasProperty(t, email, "plan", "pro") }),
				},
			},
		},
	})
}

// TestAccContact_replaceEmail checks that changing the email replaces the
// contact (Resend's update API takes no email), and that a case-only change
// is an in-place update.
func TestAccContact_replaceEmail(t *testing.T) {
	email, renamed := testEmail(t), testEmail(t)
	differentID := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            contactConfig(email, `  first_name = "Ada"`),
				ConfigStateChecks: []statecheck.StateCheck{differentID.AddStateValue(contactAddr, tfjsonpath.New("id"))},
			},
			{
				// A case-only change is an in-place update, not a replacement.
				Config: contactConfig(strings.ToUpper(email), `  first_name = "Ada"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             contactUpdate,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("email"), str(strings.ToUpper(email))),
				},
			},
			{
				Config: contactConfig(renamed, `  first_name = "Ada"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             contactReplace,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					differentID.AddStateValue(contactAddr, tfjsonpath.New("id")),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("email"), str(renamed)),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), str("Ada")),
				},
			},
		},
	})
}

// TestAccContact_unsubscribedKept checks that unsubscribed, once set, is kept
// when it is removed from the configuration, as an Optional+Computed value.
func TestAccContact_unsubscribedKept(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: contactConfig(email, `  unsubscribed = true`)},
			{
				Config:           contactConfig(email, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("unsubscribed"), knownvalue.Bool(true)),
				},
			},
		},
	})
}

func TestAccContact_import(t *testing.T) {
	email := testEmail(t)
	cfg := contactConfig(email, `
  first_name = "Ada"
  last_name  = "Lovelace"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      contactAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    contactAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// By email, in any case.
				ResourceName:      contactAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateId:     strings.ToUpper(email),
				ImportStateVerify: true,
			},
			{
				ResourceName:    contactAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   missingID,
				ExpectError:     regexp.MustCompile(`not found`),
			},
			{
				ResourceName:    contactAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "tfacc-nobody@example.com",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccContact_generateConfig(t *testing.T) {
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: contactConfig(email, `  first_name = "Ada"`)},
			{
				ResourceName:    contactAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccContact_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the contact behind Terraform's back through the fake")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: contactConfig(email, "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.ContactsCollection, fakeContactID(t, email)) {
						t.Fatalf("contact %s not found in the fake", email)
					}
				},
				Config: contactConfig(email, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(contactAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccContact_createReadBackFails checks that when reading a new contact
// back fails, the apply errors, the contact is saved to state and tainted,
// and the next apply replaces it: the account ends with one contact.
func TestAccContact_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email := testEmail(t)
	cfg := contactConfig(email, `  first_name = "Ada"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					// Create checks whether the email has a contact first;
					// fail the read that follows the create.
					acctest.Fake().FailAfter("POST", "/contacts", "GET", "/contacts/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new contact`),
			},
			{
				PreConfig: func() {
					if n := countContacts(email); n != 1 {
						t.Fatalf("%d contacts after the failed create, want the 1 that was created", n)
					}
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: contactReplace},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countContacts(email); n != 1 {
							return fmt.Errorf("%d contacts with the email, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccContact_updateReadBackFails checks that when reading a contact back
// after an update fails, the apply errors but state holds the new values, so
// the next plan is empty.
func TestAccContact_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email := testEmail(t)
	after := contactConfig(email, `  first_name = "Grace"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: contactConfig(email, `  first_name = "Ada"`)},
			{
				PreConfig: func() {
					// The refresh before the apply reads the contact too; fail
					// the read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/contacts/", "GET", "/contacts/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading contact after update`),
			},
			{
				Config:           after,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), str("Grace")),
				},
			},
		},
	})
}

// TestAccContact_dashboardEdit checks that changes made outside Terraform
// show up as drift and are reverted, including a property set elsewhere.
func TestAccContact_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "edits the contact directly in the fake")
	email, prefix := testEmail(t), propertyPrefix(t)
	cfg := propertiesConfig(prefix) + contactConfig(email, `
  first_name = "Mine"
  properties = {
    (resend_contact_property.city.key) = "London"
  }`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					acctest.Fake().Patch(fakeresend.ContactsCollection, fakeContactID(t, email), map[string]any{
						"first_name": "Theirs",
						"properties": map[string]any{prefix + "_city": "Rome", prefix + "_age": float64(5)},
					})
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: contactUpdate, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("first_name"), str("Mine")),
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						prefix + "_city": str("London"),
					})),
				},
			},
		},
	})
}

// TestAccContact_propertiesUnmanagedIgnored checks that only configured
// property keys are managed: fallback values and properties set outside
// Terraform leave the plan empty, and a contact without properties keeps null.
func TestAccContact_propertiesUnmanagedIgnored(t *testing.T) {
	acctest.SkipIfReal(t, "makes the fake report fallback values and sets a property behind Terraform's back")
	acctest.Fake().ReturnPropertyFallbacks(true)
	t.Cleanup(func() { acctest.Fake().ReturnPropertyFallbacks(false) })
	email, bare, prefix := testEmail(t), testEmail(t), propertyPrefix(t)
	cfg := fmt.Sprintf(`
resource "resend_contact_property" "city" {
  key            = "%[1]s_city"
  type           = "string"
  fallback_value = "Nowhere"
}

resource "resend_contact_property" "age" {
  key            = "%[1]s_age"
  type           = "number"
  fallback_value = 0
}

resource "resend_contact" "bare" {
  email      = %[2]q
  depends_on = [resend_contact_property.city, resend_contact_property.age]
}
`, prefix, bare) + contactConfig(email, `
  properties = {
    (resend_contact_property.city.key) = "London"
  }
  depends_on = [resend_contact_property.age]`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("properties"), knownvalue.ObjectExact(map[string]knownvalue.Check{
						prefix + "_city": str("London"),
					})),
					statecheck.ExpectKnownValue("resend_contact.bare", tfjsonpath.New("properties"), knownvalue.Null()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				PreConfig: func() {
					acctest.Fake().Patch(fakeresend.ContactsCollection, fakeContactID(t, email), map[string]any{
						"properties": map[string]any{prefix + "_city": "London", prefix + "_age": float64(5)},
					})
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
			},
		},
	})
}

// TestAccContact_importProperties checks that an import reads every property
// the contact has.
func TestAccContact_importProperties(t *testing.T) {
	email, prefix := testEmail(t), propertyPrefix(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: propertiesConfig(prefix) + contactConfig(email, `
  properties = {
    (resend_contact_property.city.key) = "Oslo"
    (resend_contact_property.age.key)  = 7
  }`),
			},
			{
				ResourceName:      contactAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
		},
	})
}

// seedContact adds a contact to the fake, as if made outside Terraform.
func seedContact(t *testing.T, email string) {
	t.Helper()
	id := acctest.Fake().Collection(fakeresend.ContactsCollection).Create(map[string]any{
		"email": strings.ToLower(email), "first_name": "Theirs", "last_name": nil, "unsubscribed": false,
		"properties": map[string]any{}, "created_at": "2026-01-01 00:00:00+00",
	})
	t.Cleanup(func() { acctest.Fake().Delete(fakeresend.ContactsCollection, id) })
}

// TestAccContact_refusesExisting checks that creating a contact for an email
// that already has one, however its case is written, is an error that points
// at import, and that the existing contact is left alone.
func TestAccContact_refusesExisting(t *testing.T) {
	acctest.SkipIfReal(t, "seeds a contact through the fake")
	for name, mixed := range map[string]bool{"lower": false, "mixed": true} {
		t.Run(name, func(t *testing.T) {
			email := testEmail(t)
			written := email
			if mixed {
				written = strings.ToUpper(email)
			}
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				CheckDestroy: func(*terraform.State) error {
					if n := countContacts(email); n != 1 {
						return fmt.Errorf("%d contacts for %s, want the 1 that existed", n, email)
					}
					return nil
				},
				Steps: []resource.TestStep{
					{
						PreConfig: func() {
							seedContact(t, email)
							resetRequests()
						},
						Config:      contactConfig(written, `  first_name = "Mine"`),
						ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+contact.*terraform\s+import`),
					},
					{
						PreConfig: func() {
							for _, r := range acctest.Fake().Requests() {
								if r.Method == "POST" || r.Method == "PATCH" {
									t.Fatalf("%s %s sent; the existing contact must be left alone", r.Method, r.Path)
								}
							}
						},
						Config:   contactConfig(written, `  first_name = "Mine"`),
						PlanOnly: true,
						// The refused contact is not in state, so it is still
						// planned for creation.
						ExpectNonEmptyPlan: true,
					},
				},
			})
		})
	}
}

// TestAccContact_refusesExistingOnRace checks that a contact made between the
// existence check and the create is not taken over: the create's conflict is
// reported the same way.
func TestAccContact_refusesExistingOnRace(t *testing.T) {
	acctest.SkipIfReal(t, "seeds a contact and injects a failure through the fake")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		CheckDestroy: func(*terraform.State) error {
			if n := countContacts(email); n != 1 {
				return fmt.Errorf("%d contacts for %s, want the 1 that existed", n, email)
			}
			return nil
		},
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					seedContact(t, email)
					// The check finds nothing; the POST then meets the contact.
					acctest.Fake().FailNext("GET", "/contacts/", 404, nil, `{"statusCode":404,"name":"not_found","message":"Contact not found"}`)
				},
				Config:      contactConfig(email, ""),
				ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+contact.*terraform\s+import`),
			},
		},
	})
}

// TestAccContact_existenceCheckFails checks that an error other than
// not-found from the check before creating aborts the create: nothing is
// made.
func TestAccContact_existenceCheckFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	email := testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/contacts/", 422, nil, failBody)
				},
				Config:      contactConfig(email, ""),
				ExpectError: regexp.MustCompile(`Checking whether the contact exists`),
			},
			{
				PreConfig: func() {
					if n := countContacts(email); n != 0 {
						t.Fatalf("%d contacts after the failed check, want 0", n)
					}
				},
				Config: contactConfig(email, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
			},
		},
	})
}

// specialLocalParts are characters that are valid in an email's local part
// but mean something in a URL path, so a lookup by email must escape them.
var specialLocalParts = map[string]string{
	"percent": "%", "question": "?", "hash": "#", "plus": "+", "slash": "/",
}

// TestAccContact_specialCharactersInEmail checks the lookups that put an
// email in the URL path: the existence check before create, import by email
// and the data source by email.
func TestAccContact_specialCharactersInEmail(t *testing.T) {
	acctest.SkipIfReal(t, "seeds contacts through the fake")
	for name, char := range specialLocalParts {
		t.Run(name, func(t *testing.T) {
			email := acctest.RandomName(t) + char + "x@example.com"
			var seeded string
			resource.Test(t, resource.TestCase{
				PreCheck:                 func() { acctest.PreCheck(t) },
				ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
				Steps: []resource.TestStep{
					{
						// The existence check finds the existing contact.
						PreConfig: func() {
							seeded = acctest.Fake().Collection(fakeresend.ContactsCollection).Create(map[string]any{
								"email": email, "first_name": "Theirs", "last_name": nil, "unsubscribed": false,
								"properties": map[string]any{}, "created_at": "2026-01-01 00:00:00+00",
							})
						},
						Config:      contactConfig(email, ""),
						ExpectError: regexp.MustCompile(`(?s)already\s+has\s+a\s+contact`),
					},
					{
						// Without it, the check finds nothing and the contact is created.
						PreConfig: func() { acctest.Fake().Delete(fakeresend.ContactsCollection, seeded) },
						Config: contactConfig(email, "") + `
data "resend_contact" "by_email" {
  email = resend_contact.test.email
}
`,
						ConfigStateChecks: []statecheck.StateCheck{
							statecheck.ExpectKnownValue(contactAddr, tfjsonpath.New("email"), str(email)),
							statecheck.CompareValuePairs("data.resend_contact.by_email", tfjsonpath.New("id"),
								contactAddr, tfjsonpath.New("id"), compare.ValuesSame()),
						},
					},
					{
						ResourceName:      contactAddr,
						ImportState:       true,
						ImportStateKind:   resource.ImportCommandWithID,
						ImportStateId:     email,
						ImportStateVerify: true,
					},
				},
			})
		})
	}
}
