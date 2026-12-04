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

const agentAddr = "resend_inbox_agent.test"

// agentConfig is an inbox "test" at address and a resend_inbox_agent "test"
// on it with the given arguments.
func agentConfig(address, extra string) string {
	return inboxConfig(address, "") + `
resource "resend_inbox_agent" "test" {
  inbox_id = resend_inbox.test.id
` + extra + `
}
`
}

// fakeAgent returns the agent settings of the inbox with the address in the
// fake.
func fakeAgent(t *testing.T, address string) map[string]any {
	t.Helper()
	_, in, ok := acctest.Fake().Collection(fakeresend.InboxesCollection).Find(func(o map[string]any) bool { return o["email_address"] == address })
	if !ok {
		t.Fatalf("inbox %s not found in the fake", address)
	}
	return in["agent"].(map[string]any)
}

// checkFakeAgent is a state check on the agent settings in the fake: want maps
// instructions, tone and actions to what they should be (actions as a
// []any); it passes against the real API.
func checkFakeAgent(t *testing.T, address string, want map[string]any) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		got := fakeAgent(t, address)
		for k, v := range want {
			if fmt.Sprint(got[k]) != fmt.Sprint(v) {
				return fmt.Errorf("fake agent %s = %v, want %v", k, got[k], v)
			}
		}
		return nil
	})
}

// seedAgent sets agent settings in the fake as the dashboard would.
func seedAgent(t *testing.T, address string, agent map[string]any) {
	t.Helper()
	acctest.Fake().Patch(fakeresend.InboxesCollection, fakeInboxID(t, address), map[string]any{"agent": agent})
}

func TestAccInboxAgent_basic(t *testing.T) {
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, `
  instructions = "Be brief and kind."
  tone         = "concise_casual"
  actions      = ["draft_reply", "archive"]`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.CompareValuePairs(agentAddr, tfjsonpath.New("id"), inboxAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.CompareValuePairs(agentAddr, tfjsonpath.New("inbox_id"), inboxAddr, tfjsonpath.New("id"), compare.ValuesSame()),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), str("Be brief and kind.")),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("concise_casual")),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("actions"), knownvalue.SetExact([]knownvalue.Check{str("draft_reply"), str("archive")})),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccInboxAgent_identity(t *testing.T) {
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, `  tone = "expanded_professional"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(agentAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(agentAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    agentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccInboxAgent_update(t *testing.T) {
	address := testAddress(t, testDomain(t))
	update := func(extra string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:            agentConfig(address, extra),
			ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: updateAction(agentAddr), PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: checks,
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: agentConfig(address, "  instructions = \"One\"\n  tone = \"concise_casual\"\n  actions = [\"archive\"]")},
			update("  instructions = \"Two\"\n  tone = \"concise_casual\"\n  actions = [\"archive\"]",
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), str("Two")),
				checkFakeAgent(t, address, map[string]any{"instructions": "Two"})),
			update("  instructions = \"Two\"\n  tone = \"expanded_casual\"\n  actions = [\"archive\"]",
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("expanded_casual")),
				checkFakeAgent(t, address, map[string]any{"tone": "expanded_casual"})),
			update("  instructions = \"Two\"\n  tone = \"expanded_casual\"\n  actions = [\"archive\", \"mark_as_spam\", \"move_to_trash\"]",
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("actions"), knownvalue.SetExact([]knownvalue.Check{str("archive"), str("mark_as_spam"), str("move_to_trash")})),
				checkFakeAgent(t, address, map[string]any{"actions": []any{"archive", "mark_as_spam", "move_to_trash"}})),
			// An empty set disables every action.
			update("  instructions = \"Two\"\n  tone = \"expanded_casual\"\n  actions = []",
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("actions"), knownvalue.SetSizeExact(0)),
				checkFakeAgent(t, address, map[string]any{"actions": []any{}})),
		},
	})
}

// TestAccInboxAgent_clearOnRemove checks that removing a setting from the
// configuration clears it in Resend: tone and instructions are sent as null,
// and removing actions sends an empty list.
func TestAccInboxAgent_clearOnRemove(t *testing.T) {
	address := testAddress(t, testDomain(t))
	full := "  instructions = \"Be kind.\"\n  tone = \"concise_professional\"\n  actions = [\"archive\"]"
	requestBody := func(want string) statecheck.StateCheck {
		return acctest.CheckFunc(func() error {
			if !acctest.UsingFake() {
				return nil
			}
			body, ok := lastRequestBody("PATCH", "/inboxes/[^/]+/agent")
			if !ok || strings.TrimSpace(body) != want {
				return fmt.Errorf("PATCH body = %q, want %s", body, want)
			}
			return nil
		})
	}
	removal := func(extra string, body string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			PreConfig:        resetRequests,
			Config:           agentConfig(address, extra),
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(agentAddr), PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				requestBody(body),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: agentConfig(address, full)},
			removal("  instructions = \"Be kind.\"\n  actions = [\"archive\"]", `{"tone":null}`,
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), knownvalue.Null()),
				checkFakeAgent(t, address, map[string]any{"tone": nil, "instructions": "Be kind.", "actions": []any{"archive"}})),
			removal("  actions = [\"archive\"]", `{"instructions":null}`,
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), knownvalue.Null()),
				checkFakeAgent(t, address, map[string]any{"instructions": nil, "actions": []any{"archive"}})),
			removal("", `{"actions":[]}`,
				statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("actions"), knownvalue.Null()),
				checkFakeAgent(t, address, map[string]any{"actions": []any{}})),
		},
	})
}

// TestAccInboxAgent_unmanagedLeftAlone checks that a setting that is not in
// the configuration is not touched, whatever Resend holds for it, and that
// destroying the resource clears only the settings it manages.
func TestAccInboxAgent_unmanagedLeftAlone(t *testing.T) {
	acctest.SkipIfReal(t, "sets agent settings directly in the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "")},
			{
				PreConfig: func() {
					seedAgent(t, address, map[string]any{"instructions": "From the dashboard", "tone": "concise_casual", "actions": []any{"archive"}})
				},
				Config: agentConfig(address, `  tone = "expanded_casual"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("expanded_casual")),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), knownvalue.Null()),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("actions"), knownvalue.Null()),
					checkFakeAgent(t, address, map[string]any{"instructions": "From the dashboard", "tone": "expanded_casual", "actions": []any{"archive"}}),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// A change made outside Terraform to a setting it does not
				// manage is no drift.
				PreConfig: func() {
					seedAgent(t, address, map[string]any{"instructions": "Edited", "tone": "expanded_casual", "actions": []any{}})
				},
				Config:   agentConfig(address, `  tone = "expanded_casual"`),
				PlanOnly: true,
			},
			{
				// Destroying the resource clears the tone it managed and
				// leaves the instructions.
				Config: inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					checkFakeAgent(t, address, map[string]any{"instructions": "Edited", "tone": nil}),
				},
			},
		},
	})
}

// TestAccInboxAgent_destroyClears checks that destroying the resource clears
// the settings it manages.
func TestAccInboxAgent_destroyClears(t *testing.T) {
	acctest.SkipIfReal(t, "reads agent settings from the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: agentConfig(address, "  instructions = \"Be kind.\"\n  tone = \"concise_casual\"\n  actions = [\"archive\"]")},
			{
				Config: inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					checkFakeAgent(t, address, map[string]any{"instructions": nil, "tone": nil, "actions": []any{}}),
				},
			},
		},
	})
}

// TestAccInboxAgent_empty checks that the resource with no settings makes no
// request that writes, and that destroying it writes nothing either.
func TestAccInboxAgent_empty(t *testing.T) {
	acctest.SkipIfReal(t, "counts requests in the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "")},
			{
				PreConfig: resetRequests,
				Config:    agentConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), knownvalue.Null()),
					expectRequests("PATCH", "/inboxes/[^/]+/agent", 0),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				PreConfig: resetRequests,
				Config:    inboxConfig(address, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("PATCH", "/inboxes/[^/]+/agent", 0),
				},
			},
		},
	})
}

// TestAccInboxAgent_whitespace checks that instructions Resend trims, as a
// heredoc's trailing newline is, are kept as written with an empty plan.
func TestAccInboxAgent_whitespace(t *testing.T) {
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, `
  instructions = <<-EOT
    Be kind.
    Be brief.
  EOT`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), str("Be kind.\nBe brief.\n")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

func TestAccInboxAgent_validation(t *testing.T) {
	cfg := func(extra string) string {
		return `
resource "resend_inbox_agent" "test" {
  inbox_id = "x"
` + extra + `
}
`
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg(`tone = "rude"`), ExpectError: regexp.MustCompile(`(?s)value\s+must\s+be\s+one\s+of`)},
			{Config: cfg(`actions = ["fly"]`), ExpectError: regexp.MustCompile(`(?s)value\s+must\s+be\s+one\s+of`)},
			{Config: cfg(`instructions = "  "`), ExpectError: regexp.MustCompile(`(?s)must\s+not\s+be\s+blank`)},
			{Config: cfg(`instructions = ""`), ExpectError: regexp.MustCompile(`(?s)length\s+must\s+be\s+between\s+1\s+and\s+4000`)},
			{Config: cfg(`instructions = "` + strings.Repeat("a", 4001) + `"`), ExpectError: regexp.MustCompile(`(?s)length\s+must\s+be\s+between\s+1\s+and\s+4000`)},
		},
	})
}

func TestAccInboxAgent_import(t *testing.T) {
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, "  instructions = \"Be kind.\"\n  tone = \"concise_casual\"\n  actions = [\"archive\"]")
	inboxID := func(s *terraform.State) (string, error) {
		return s.RootModule().Resources[agentAddr].Primary.Attributes["inbox_id"], nil
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      agentAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: inboxID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      agentAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: inboxID,
			},
			{
				ResourceName:    agentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   missingID,
				ExpectError:     regexp.MustCompile(`Cannot import non-existent remote object`),
			},
		},
	})
}

// TestAccInboxAgent_importTakesEverything checks that an import reads every
// setting the inbox has, including those a configuration would not manage.
func TestAccInboxAgent_importTakesEverything(t *testing.T) {
	acctest.SkipIfReal(t, "sets agent settings directly in the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "")},
			{
				PreConfig: func() {
					seedAgent(t, address, map[string]any{"instructions": "Hello", "tone": "concise_casual", "actions": []any{"archive"}})
				},
				Config: inboxConfig(address, "") + `
import {
  to = resend_inbox_agent.test
  id = resend_inbox.test.id
}

resource "resend_inbox_agent" "test" {
  inbox_id     = resend_inbox.test.id
  instructions = "Hello"
  tone         = "concise_casual"
  actions      = ["archive"]
}
`,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
			},
		},
	})
}

func TestAccInboxAgent_generateConfig(t *testing.T) {
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: agentConfig(address, `  tone = "concise_casual"`)},
			{
				ResourceName:    agentAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportStateIdFunc: func(s *terraform.State) (string, error) {
					return s.RootModule().Resources[agentAddr].Primary.Attributes["inbox_id"], nil
				},
				GenerateConfig: true,
			},
		},
	})
}

// TestAccInboxAgent_disappears checks that agent settings whose inbox was
// deleted outside Terraform are created again with the new inbox.
func TestAccInboxAgent_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the inbox behind Terraform's back through the fake")
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, `  tone = "concise_casual"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.InboxesCollection, fakeInboxID(t, address)) {
						t.Fatalf("inbox %s not found in the fake", address)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             []plancheck.PlanCheck{plancheck.ExpectResourceAction(agentAddr, plancheck.ResourceActionCreate)},
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{checkFakeAgent(t, address, map[string]any{"tone": "concise_casual"})},
			},
		},
	})
}

// TestAccInboxAgent_dashboardEdit checks that a managed setting changed
// outside Terraform shows up as drift and is reverted.
func TestAccInboxAgent_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "sets agent settings directly in the fake")
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, "  instructions = \"Mine\"\n  tone = \"concise_casual\"")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					seedAgent(t, address, map[string]any{"instructions": nil, "tone": "expanded_casual", "actions": []any{}})
				},
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction(agentAddr), PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("instructions"), str("Mine")),
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("concise_casual")),
					checkFakeAgent(t, address, map[string]any{"instructions": "Mine", "tone": "concise_casual"}),
				},
			},
		},
	})
}

// TestAccInboxAgent_createReadBackFails checks that when reading the settings
// back after creating the resource fails, the apply errors, the resource is
// saved to state and tainted, and the next apply replaces it.
func TestAccInboxAgent_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	cfg := agentConfig(address, `  tone = "concise_casual"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/inboxes/", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the inbox agent settings`),
			},
			{
				Config:           cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction(agentAddr)},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("concise_casual")),
					checkFakeAgent(t, address, map[string]any{"tone": "concise_casual"}),
				},
			},
		},
	})
}

// TestAccInboxAgent_updateReadBackFails checks that when reading the settings
// back after an update fails, the apply errors but state holds the new
// values, so the next plan is empty.
func TestAccInboxAgent_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	address := testAddress(t, testDomain(t))
	after := agentConfig(address, `  tone = "expanded_casual"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: agentConfig(address, `  tone = "concise_casual"`)},
			{
				PreConfig: func() {
					acctest.Fake().FailAfter("PATCH", "/inboxes/", "GET", "/inboxes/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading inbox agent settings after update`),
			},
			{
				Config:           after,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("tone"), str("expanded_casual")),
				},
			},
		},
	})
}

// TestAccInboxAgent_readBackFailsWithoutWrite checks the Create path that
// writes nothing (no setting configured): when reading the settings back
// fails, the apply fails and nothing is saved, because nothing was changed.
func TestAccInboxAgent_readBackFailsWithoutWrite(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure in the fake")
	address := testAddress(t, testDomain(t))
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: inboxConfig(address, "")},
			{
				PreConfig: func() {
					resetRequests()
					acctest.Fake().FailNext("GET", "/inboxes/"+fakeInboxID(t, address)+"/agent", 422, nil,
						`{"statusCode":422,"name":"validation_error","message":"agent settings unavailable"}`)
				},
				Config:      agentConfig(address, ""),
				ExpectError: regexp.MustCompile(`(?s)Reading the inbox agent settings.*agent settings unavailable`),
			},
			{
				PreConfig: func() {
					for _, r := range acctest.Fake().Requests() {
						if r.Method == "PATCH" {
							t.Errorf("the failed apply sent PATCH %s; it should write nothing", r.Path)
						}
					}
				},
				Config: agentConfig(address, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					// Nothing was saved, so the agent is created again.
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(agentAddr, plancheck.ResourceActionCreate)},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(agentAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
				},
			},
		},
	})
}
