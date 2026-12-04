package automation_test

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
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

const automationAddr = "resend_automation.test"

var (
	updateAction  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(automationAddr, plancheck.ResourceActionUpdate)}
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(automationAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func attr(addr, name string, check knownvalue.Check) statecheck.StateCheck {
	return statecheck.ExpectKnownValue(addr, tfjsonpath.New(name), check)
}

func TestAccAutomation_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.basic(name),
				ConfigStateChecks: []statecheck.StateCheck{
					attr(automationAddr, "id", knownvalue.NotNull()),
					attr(automationAddr, "name", str(name)),
					attr(automationAddr, "enabled", knownvalue.Bool(false)),
					attr(automationAddr, "steps", str(`[{"config":{"event_name":"`+c.event+`"},"key":"start","type":"trigger"},`+
						`{"config":{"duration":"1 hour"},"key":"wait","type":"delay"}]`)),
					attr(automationAddr, "connections", str(`[{"from":"start","to":"wait"}]`)),
					attr(automationAddr, "created_at", knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

func TestAccAutomation_identity(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: c.basic(name),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(automationAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(automationAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    automationAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

// TestAccAutomation_jsonKeyOrder checks that steps and connections that
// differ only in key order, spacing, connection order, an explicit default
// connection type or a null config key plan nothing.
func TestAccAutomation_jsonKeyOrder(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	const reordered = `jsonencode([
    { type = "trigger", config = { event_name = resend_event.trigger.name }, key = "start" },
    { config = { duration = "2 hours" }, type = "delay", key = "wait" },
    { key = "verified", config = { timeout = "1 day", event_name = resend_event.trigger.name, filter_rule = null }, type = "wait_for_event" },
  ])`
	const reorderedConnections = `jsonencode([
    { to = "verified", type = "default", from = "wait" },
    { from = "start", to = "wait" },
  ])`
	// Written as JSON text with its own spacing and key order, not jsonencode.
	literal := fmt.Sprintf(`"[ {\"type\": \"trigger\", \"key\": \"start\", \"config\": {\"event_name\": \"%s\"}}, `+
		`{\"key\": \"wait\", \"type\": \"delay\", \"config\": {\"duration\": \"2 hours\"}}, `+
		`{\"key\": \"verified\", \"type\": \"wait_for_event\", \"config\": {\"timeout\": \"1 day\", \"event_name\": \"%s\"}} ]"`,
		c.event, c.event)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:           c.automation(name, threeSteps, threeConnections, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				Config:           c.automation(name, reordered, reorderedConnections, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan, PostApplyPostRefresh: emptyPlan},
			},
			{
				Config:           c.automation(name, literal, threeConnections, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan, PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccAutomation_serverDefaults checks that what the API adds to steps
// (an id, a config default of null) and connections (the default type) does
// not show as a change, while a real change made outside Terraform does.
func TestAccAutomation_serverDefaults(t *testing.T) {
	acctest.SkipIfReal(t, "edits the automation behind Terraform's back through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	patchSteps := func(edit func(steps []any)) func() {
		return func() {
			id, a, ok := fakeAutomation(name)
			if !ok {
				t.Fatalf("automation %s not found in the fake", name)
			}
			steps := a["steps"].([]any)
			edit(steps)
			acctest.Fake().Patch(fakeresend.AutomationsCollection, id, map[string]any{"steps": steps})
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.basic(name),
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						// The fake stores the connection with its default type.
						_, a, _ := fakeAutomation(name)
						if b, _ := json.Marshal(a["connections"]); string(b) != `[{"from":"start","to":"wait","type":"default"}]` {
							return fmt.Errorf("connections in the fake = %s", b)
						}
						return nil
					}),
				},
			},
			{
				PreConfig: patchSteps(func(steps []any) {
					for i, s := range steps {
						step := s.(map[string]any)
						step["id"] = fmt.Sprintf("step_%d", i)
						step["config"].(map[string]any)["note"] = nil
					}
				}),
				Config:           c.basic(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
			},
			{
				PreConfig: patchSteps(func(steps []any) {
					steps[1].(map[string]any)["config"].(map[string]any)["duration"] = "3 hours"
				}),
				Config:           c.basic(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccAutomation_serverConfigDefault checks what happens when Resend
// returns a step config with a non-null default the configuration lacks: the
// create succeeds (with a warning) and keeps the configured steps, and the
// next refresh shows the API's steps, so the plan shows the difference
// instead of failing the apply or replacing the automation.
func TestAccAutomation_serverConfigDefault(t *testing.T) {
	acctest.SkipIfReal(t, "makes the fake fill in a config default")
	c := newConfig(t)
	name := acctest.RandomName(t)
	t.Cleanup(func() { acctest.Fake().SetAutomationConfigDefault("retries", nil) })
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() { acctest.Fake().SetAutomationConfigDefault("retries", 3) },
				Config:    c.basic(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					// After the refresh, state holds the API's steps, so the
					// difference shows as an in-place update.
					PostApplyPostRefresh: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(automationAddr, plancheck.ResourceActionUpdate),
						plancheck.ExpectKnownValue(automationAddr, tfjsonpath.New("steps"),
							knownvalue.StringExact(`[{"config":{"event_name":"`+c.event+`"},"key":"start","type":"trigger"},`+
								`{"config":{"duration":"1 hour"},"key":"wait","type":"delay"}]`)),
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					// The apply kept the configured steps.
					attr(automationAddr, "steps", str(`[{"config":{"event_name":"`+c.event+`"},"key":"start","type":"trigger"},`+
						`{"config":{"duration":"1 hour"},"key":"wait","type":"delay"}]`)),
					acctest.CheckFunc(func() error {
						if n := countAutomations(name); n != 1 {
							return fmt.Errorf("%d automations with the name, want 1", n)
						}
						return nil
					}),
				},
				ExpectNonEmptyPlan: true,
			},
		},
	})
}

// TestAccAutomation_update changes the name, the status and the graph in
// place, and checks what each update sends: the status alone when only
// enabled changes, and steps and connections always together.
func TestAccAutomation_update(t *testing.T) {
	c := newConfig(t)
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	patchBodies := func(want func(bodies []string) error) statecheck.StateCheck {
		return acctest.CheckFunc(func() error {
			if !acctest.UsingFake() {
				return nil
			}
			return want(requestBodies("PATCH", "/automations/[^/]+"))
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:            c.basic(name),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(automationAddr, tfjsonpath.New("id"))},
			},
			{
				PreConfig:        resetRequests,
				Config:           c.automation(name, twoSteps, oneConnection, "  enabled = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(automationAddr, tfjsonpath.New("id")),
					attr(automationAddr, "enabled", knownvalue.Bool(true)),
					patchBodies(func(bodies []string) error {
						if len(bodies) != 1 || bodies[0] != `{"status":"enabled"}` {
							return fmt.Errorf("PATCH bodies = %v, want the status alone", bodies)
						}
						return nil
					}),
				},
			},
			{
				PreConfig:        resetRequests,
				Config:           c.automation(renamed, threeSteps, threeConnections, "  enabled = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(automationAddr, tfjsonpath.New("id")),
					attr(automationAddr, "name", str(renamed)),
					patchBodies(func(bodies []string) error {
						if len(bodies) != 1 || !strings.Contains(bodies[0], `"steps":`) || !strings.Contains(bodies[0], `"connections":`) ||
							strings.Contains(bodies[0], `"status"`) {
							return fmt.Errorf("PATCH bodies = %v, want name, steps and connections", bodies)
						}
						return nil
					}),
				},
			},
			{
				// Connections alone change: steps are sent too.
				PreConfig: resetRequests,
				Config: c.automation(renamed, threeSteps, `jsonencode([
    { from = "start", to = "verified" },
    { from = "verified", to = "wait", type = "event_received" },
  ])`, "  enabled = true"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					patchBodies(func(bodies []string) error {
						if len(bodies) != 1 || !strings.Contains(bodies[0], `"steps":`) || !strings.Contains(bodies[0], `"connections":`) ||
							strings.Contains(bodies[0], `"name"`) {
							return fmt.Errorf("PATCH bodies = %v, want steps and connections", bodies)
						}
						return nil
					}),
				},
			},
			{
				// Status and graph change together: one PATCH carries both.
				PreConfig:        resetRequests,
				Config:           c.basic(renamed),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(automationAddr, tfjsonpath.New("id")),
					attr(automationAddr, "enabled", knownvalue.Bool(false)),
					patchBodies(func(bodies []string) error {
						if len(bodies) != 1 || !strings.Contains(bodies[0], `"status":"disabled"`) ||
							!strings.Contains(bodies[0], `"steps":`) || !strings.Contains(bodies[0], `"connections":`) ||
							strings.Contains(bodies[0], `"name"`) {
							return fmt.Errorf("PATCH bodies = %v, want one with status, steps and connections", bodies)
						}
						return nil
					}),
				},
			},
		},
	})
}

func TestAccAutomation_invalidStepType(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.automation(name, `jsonencode([
    { key = "start", type = "trigger", config = { event_name = "x" } },
    { key = "post", type = "send_sms", config = {} },
  ])`, oneConnection, ""),
				ExpectError: regexp.MustCompile(`(?s)Invalid step type.*Step 1 of steps has the type\s+"send_sms"`),
			},
		},
	})
}

func TestAccAutomation_validation(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	tooMany := make([]string, 151)
	for i := range tooMany {
		tooMany[i] = fmt.Sprintf(`{ key = "s%d", type = "delay", config = { duration = "1 hour" } }`, i)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      c.automation(name, `jsonencode([])`, `jsonencode([])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Invalid number of steps.*between 1 and 150 steps`),
			},
			{
				Config:      c.automation(name, "jsonencode(["+strings.Join(tooMany, ",")+"])", `jsonencode([])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Invalid number of steps.*has 151`),
			},
			{
				Config:      c.automation(name, `jsonencode({ key = "start" })`, `jsonencode([])`, ""),
				ExpectError: regexp.MustCompile(`must be a JSON array`),
			},
			{
				Config:      c.automation(name, `jsonencode([{ type = "trigger" }])`, `jsonencode([])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Invalid step.*must have a key`),
			},
			{
				Config:      c.automation(name, twoSteps, `jsonencode([{ from = "start" }])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Invalid connection.*must have from and to`),
			},
			{
				Config: c.automation(name, `jsonencode([
    { key = "start", type = "trigger", confg = { event_name = "x" } },
  ])`, `jsonencode([])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Unknown step key.*Step 0 of steps has the unknown key\(s\) confg`),
			},
			{
				Config:      c.automation(name, twoSteps, `jsonencode([{ from = "start", to = "wait", kind = "timeout" }])`, ""),
				ExpectError: regexp.MustCompile(`(?s)Unknown connection key.*unknown key\(s\) kind`),
			},
			{
				Config:      c.automation(name, twoSteps, `"[1,"`, ""),
				ExpectError: regexp.MustCompile(`Invalid JSON String Value`),
			},
			{
				Config: `
resource "resend_automation" "test" {
  name  = "x"
  steps = jsonencode([{ key = "start", type = "trigger", config = {} }])
}
`,
				ExpectError: regexp.MustCompile(`(?s)Missing required argument.*"connections" is required`),
			},
		},
	})
}

func TestAccAutomation_import(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: c.automation(name, threeSteps, threeConnections, "  enabled = true")},
			{
				ResourceName:      automationAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    automationAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
			{
				ResourceName:    automationAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccAutomation_generateConfig(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				ResourceName:    automationAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccAutomation_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the automation behind Terraform's back through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.AutomationsCollection, fakeAutomationID(t, name)) {
						t.Fatalf("automation %s not found in the fake", name)
					}
				},
				Config: c.basic(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(automationAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccAutomation_createReadBackFails checks that when reading a new
// automation back fails, it is saved to state and tainted, and the next
// apply replaces it: the account ends with one automation, not two.
func TestAccAutomation_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig:   func() { acctest.Fake().FailNext("GET", "/automations/", 422, nil, failBody) },
				Config:      c.basic(name),
				ExpectError: regexp.MustCompile(`Reading the new automation`),
			},
			{
				PreConfig: func() {
					if n := countAutomations(name); n != 1 {
						t.Fatalf("%d automations after the failed create, want the 1 that was created", n)
					}
				},
				Config:           c.basic(name),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countAutomations(name); n != 1 {
							return fmt.Errorf("%d automations with the name, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccAutomation_updateReadBackFails checks that when reading an
// automation back after an update fails, state holds what was written, so
// the next plan is empty.
func TestAccAutomation_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	updated := c.automation(name, threeSteps, threeConnections, "  enabled = true")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/automations/", "GET", "/automations/", 422, nil, failBody)
				},
				Config:      updated,
				ExpectError: regexp.MustCompile(`Reading automation after update`),
			},
			{
				Config:           updated,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					attr(automationAddr, "enabled", knownvalue.Bool(true)),
				},
			},
		},
	})
}

// TestAccAutomation_updateRejected checks that when Resend rejects an update,
// the apply fails and state keeps the old values, so the change is planned
// again.
func TestAccAutomation_updateRejected(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	updated := c.automation(name, threeSteps, threeConnections, "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				PreConfig:   func() { acctest.Fake().FailNext("PATCH", "/automations/", 422, nil, failBody) },
				Config:      updated,
				ExpectError: regexp.MustCompile(`Updating automation`),
			},
			{
				Config:           updated,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}
