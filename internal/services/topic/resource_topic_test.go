package topic_test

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
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"
	"github.com/hashicorp/terraform-plugin-testing/tfversion"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

const topicAddr = "resend_topic.test"

var (
	updateAction  = []plancheck.PlanCheck{plancheck.ExpectResourceAction(topicAddr, plancheck.ResourceActionUpdate)}
	replaceAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(topicAddr, plancheck.ResourceActionDestroyBeforeCreate)}
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func TestAccTopic_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_in", `  description = "Product news"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("name"), str(name)),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), str("Product news")),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("default_subscription"), str("opt_in")),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("private")),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccTopic_minimal checks that a topic with only the required arguments
// has no perpetual diff: description stays null and visibility is the default.
func TestAccTopic_minimal(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_out", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), knownvalue.Null()),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("private")),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("default_subscription"), str("opt_out")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: topicConfig(name, "opt_out", ""), PlanOnly: true},
		},
	})
}

func TestAccTopic_identity(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_in", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(topicAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(topicAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    topicAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccTopic_update(t *testing.T) {
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(topicAddr, tfjsonpath.New("id")),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: topicConfig(name, "opt_in", ""),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(topicAddr, tfjsonpath.New("id")),
				},
			},
			step(topicConfig(renamed, "opt_in", ""),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("name"), str(renamed))),
			step(topicConfig(renamed, "opt_in", `  description = "First"`),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), str("First"))),
			step(topicConfig(renamed, "opt_in", `  description = "Second"`),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), str("Second"))),
			step(topicConfig(renamed, "opt_in", `
  description = "Second"
  visibility  = "public"`),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("public"))),
			// Removing the description clears it, in place.
			step(topicConfig(renamed, "opt_in", `  visibility = "public"`),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), knownvalue.Null()),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("public"))),
			// Removing visibility goes back to the default.
			step(topicConfig(renamed, "opt_in", ""),
				statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("private"))),
			{
				// default_subscription cannot be changed: a new topic.
				Config:           topicConfig(renamed, "opt_out", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: replaceAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("default_subscription"), str("opt_out")),
				},
			},
		},
	})
}

func TestAccTopic_validation(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      topicConfig(name, "maybe", ""),
				ExpectError: regexp.MustCompile(`default_subscription value must be one of`),
			},
			{
				Config:      topicConfig(name, "opt_in", `  visibility = "hidden"`),
				ExpectError: regexp.MustCompile(`visibility value must be one of`),
			},
			{
				Config:      topicConfig("", "opt_in", ""),
				ExpectError: regexp.MustCompile(`Attribute name string length must be between 1 and 50`),
			},
			{
				Config:      topicConfig(strings.Repeat("a", 51), "opt_in", ""),
				ExpectError: regexp.MustCompile(`Attribute name string length must be between 1 and 50`),
			},
			{
				Config:      topicConfig(name, "opt_in", `  description = ""`),
				ExpectError: regexp.MustCompile(`Attribute description string length must be between 1 and 200`),
			},
		},
	})
}

func TestAccTopic_import(t *testing.T) {
	name := acctest.RandomName(t)
	cfg := topicConfig(name, "opt_out", `
  description = "Hello"
  visibility  = "public"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      topicAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    topicAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				ResourceName:    topicAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "d91cd9bd-1176-453e-8fc1-35364d380206",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

// TestAccTopic_importDefaultsPlanEmpty checks that importing a topic that
// uses the defaults leaves an empty plan, with visibility read from the API.
func TestAccTopic_importDefaultsPlanEmpty(t *testing.T) {
	name := acctest.RandomName(t)
	cfg := topicConfig(name, "opt_in", "")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:    topicAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				ImportPlanChecks: resource.ImportPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()},
				},
			},
		},
	})
}

func TestAccTopic_generateConfig(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: topicConfig(name, "opt_in", `  description = "Hello"`)},
			{
				ResourceName:    topicAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccTopic_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the topic behind Terraform's back through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: topicConfig(name, "opt_in", "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.TopicsCollection, fakeTopicID(t, name)) {
						t.Fatalf("topic %s not found in the fake", name)
					}
				},
				Config: topicConfig(name, "opt_in", ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(topicAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccTopic_dashboardEdit checks that changes made outside Terraform to
// description and visibility show up as drift and are reverted.
func TestAccTopic_dashboardEdit(t *testing.T) {
	acctest.SkipIfReal(t, "edits the topic directly in the fake")
	name := acctest.RandomName(t)
	cfg := topicConfig(name, "opt_in", `  description = "Mine"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				PreConfig: func() {
					acctest.Fake().Patch(fakeresend.TopicsCollection, fakeTopicID(t, name),
						map[string]any{"description": "Theirs", "visibility": "public"})
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             updateAction,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), str("Mine")),
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("visibility"), str("private")),
				},
			},
		},
	})
}

// TestAccTopic_createReadBackFails checks that when reading a new topic back
// fails, the apply errors, the topic is saved to state and tainted, and the
// next apply replaces it: the account ends with one topic, not two.
func TestAccTopic_createReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	cfg := topicConfig(name, "opt_in", `  description = "Hello"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("GET", "/topics/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Reading the new topic`),
			},
			{
				PreConfig: func() {
					if n := countTopics(name); n != 1 {
						t.Fatalf("%d topics after the failed create, want the 1 that was created", n)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: replaceAction,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					acctest.CheckFunc(func() error {
						if n := countTopics(name); n != 1 {
							return fmt.Errorf("%d topics with the name, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccTopic_updateReadBackFails checks that when reading a topic back after
// an update fails, the apply errors but state holds the new values, so the
// next plan is empty.
func TestAccTopic_updateReadBackFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	before := topicConfig(name, "opt_in", `  description = "One"`)
	after := topicConfig(name, "opt_in", `  description = "Two"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: before},
			{
				PreConfig: func() {
					// The refresh before the apply reads the topic too; fail the
					// read that follows the update.
					acctest.Fake().FailAfter("PATCH", "/topics/", "GET", "/topics/", 422, nil, failBody)
				},
				Config:      after,
				ExpectError: regexp.MustCompile(`Reading topic after update`),
			},
			{
				Config: after,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(topicAddr, tfjsonpath.New("description"), str("Two")),
				},
			},
		},
	})
}
