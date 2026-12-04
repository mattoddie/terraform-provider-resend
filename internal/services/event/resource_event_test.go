package event_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const eventAddr = "resend_event.test"

var (
	updateAction  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(eventAddr, plancheck.ResourceActionUpdate)}
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(eventAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

const schemaPlan = `  schema = { plan = "string", seats = "number" }`

func TestAccEvent_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: eventConfig(name, schemaPlan),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("name"), str(name)),
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("schema"), knownvalue.MapExact(map[string]knownvalue.Check{
						"plan": str("string"), "seats": str("number"),
					})),
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccEvent_identity(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: eventConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(eventAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(eventAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    eventAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccEvent_update adds, changes and removes the schema in place (removing
// it sends null), and replaces the event when its name changes.
func TestAccEvent_update(t *testing.T) {
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	updateStep := func(cfg string, want knownvalue.Check) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: []statecheck.StateCheck{
				sameID.AddStateValue(eventAddr, tfjsonpath.New("id")),
				statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("schema"), want),
			},
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            eventConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(eventAddr, tfjsonpath.New("id"))},
			},
			updateStep(eventConfig(name, schemaPlan), knownvalue.MapSizeExact(2)),
			updateStep(eventConfig(name, `  schema = { joined = "date" }`),
				knownvalue.MapExact(map[string]knownvalue.Check{"joined": str("date")})),
			updateStep(eventConfig(name, ""), knownvalue.Null()),
			{
				Config:           eventConfig(renamed, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("name"), str(renamed)),
				},
			},
		},
	})
}

// TestAccEvent_clearSendsNull checks that removing the schema sends schema
// null, which the SDK's request type would leave out.
func TestAccEvent_clearSendsNull(t *testing.T) {
	acctest.SkipIfReal(t, "inspects the requests the fake recorded")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: eventConfig(name, schemaPlan)},
			{
				PreConfig: func() { acctest.Fake().ResetRequests() },
				Config:    eventConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						for _, r := range acctest.Fake().Requests() {
							if r.Method != "PATCH" {
								continue
							}
							var body map[string]any
							if err := json.Unmarshal(r.Body, &body); err != nil {
								return err
							}
							if v, has := body["schema"]; !has || v != nil {
								return fmt.Errorf("PATCH body = %s, want schema null", r.Body)
							}
							return nil
						}
						return fmt.Errorf("no PATCH request")
					}),
				},
			},
		},
	})
}

func TestAccEvent_validation(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      eventConfig("resend:email.sent", ""),
				ExpectError: regexp.MustCompile(`(?s)Reserved event name.*must not start with "resend:"`),
			},
			{
				Config:      eventConfig(name, `  schema = {}`),
				ExpectError: regexp.MustCompile(`(?s)Attribute schema map must contain at\s+least 1 elements`),
			},
			{
				Config:      eventConfig(name, `  schema = { plan = "text" }`),
				ExpectError: regexp.MustCompile(`(?s)value must be one of`),
			},
			{
				Config:      eventConfig("", ""),
				ExpectError: regexp.MustCompile(`Attribute name string length must be at least 1`),
			},
		},
	})
}

func TestAccEvent_import(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: eventConfig(name, schemaPlan)},
			{
				ResourceName:      eventAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    eventAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// By name, the event's natural key.
				ResourceName:      eventAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateId:     name,
				ImportStateVerify: true,
			},
			{
				ResourceName:    eventAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccEvent_generateConfig(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: eventConfig(name, schemaPlan)},
			{
				ResourceName:    eventAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

// TestAccEvent_refusesExisting checks that creating an event whose name is
// taken fails with an import hint instead of adopting the existing event.
func TestAccEvent_refusesExisting(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: eventConfig(name, "") + fmt.Sprintf(`
resource "resend_event" "again" {
  name       = %q
  depends_on = [resend_event.test]
}
`, name),
				ExpectError: regexp.MustCompile(`(?s)Event already exists.*terraform\s+import\s+resend_event\.<name>\s+` + regexp.QuoteMeta(name)),
			},
		},
	})
}

func TestAccEvent_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the event behind Terraform's back through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: eventConfig(name, "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.EventsCollection, fakeEventID(t, name)) {
						t.Fatalf("event %s not found in the fake", name)
					}
				},
				Config: eventConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(eventAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccEvent_createReadBackFails checks that when reading a new event back
// fails, the event is saved to state and tainted, and the next apply replaces
// it: the account ends with one event, not a name conflict.
func TestAccEvent_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	cfg := eventConfig(name, schemaPlan)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { acctest.Fake().FailNext("GET", "/events/", 422, nil, failBody) },
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new event`),
			},
			{
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countEvents(name); n != 1 {
							return fmt.Errorf("%d events with the name, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccEvent_updateReadBackFails checks that when reading an event back
// after an update fails, state holds the new schema, so the next plan is
// empty.
func TestAccEvent_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: eventConfig(name, "")},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/events/", "GET", "/events/", 422, nil, failBody)
				},
				Config:      eventConfig(name, schemaPlan),
				ExpectError: regexp.MustCompile(`Reading event after update`),
			},
			{
				Config:           eventConfig(name, schemaPlan),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(eventAddr, tfjsonpath.New("schema"), knownvalue.MapSizeExact(2)),
				},
			},
		},
	})
}
