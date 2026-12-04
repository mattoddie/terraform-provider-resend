package automation_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func actionCase(t *testing.T, steps ...resource.TestStep) {
	t.Helper()
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps:                    steps,
	})
}

// actionConfig is a resend_automation_<verb> action "test" for the given
// automation ID expression.
func actionConfig(verb, automationID string) string {
	return fmt.Sprintf(`
action "resend_automation_%s" "test" {
  config {
    automation_id = %s
  }
}
`, verb, automationID)
}

// TestAccAutomation_stopAction stops an enabled automation: it reads back
// disabled, so the managing resource plans to enable it again. The refresh
// after the apply shows it; a data source in the same configuration would
// not (Terraform 1.14 can read it before the action has run).
func TestAccAutomation_stopAction(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	enabled := c.automation(name, twoSteps, oneConnection, "  enabled = true")
	stop := enabled + trigger("stop", "action.resend_automation_stop.test") + actionConfig("stop", "resend_automation.test.id")
	actionCase(t,
		resource.TestStep{Config: enabled},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    stop,
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/automations/[^/]+/stop", 1),
			},
			ConfigPlanChecks: resource.ConfigPlanChecks{
				PostApplyPostRefresh: []plancheck.PlanCheck{
					plancheck.ExpectResourceAction(automationAddr, plancheck.ResourceActionUpdate),
				},
			},
			ExpectNonEmptyPlan: true,
		},
	)
}

func TestAccAutomationStopAction_missing(t *testing.T) {
	actionCase(t, resource.TestStep{
		Config:      trigger("stop", "action.resend_automation_stop.test") + actionConfig("stop", `"d91cd9bd-1176-453e-8fc1-35364d380206"`),
		ExpectError: regexp.MustCompile(`Stopping automation`),
	})
}

// TestAccAutomationDuplicateAction_basic copies an automation. The action
// reports the new ID only in its progress message, so the test looks for the
// copy in the fake.
func TestAccAutomationDuplicateAction_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	duplicate := c.basic(name) + trigger("copy", "action.resend_automation_duplicate.test") +
		actionConfig("duplicate", "resend_automation.test.id")
	actionCase(t,
		resource.TestStep{Config: c.basic(name)},
		resource.TestStep{
			PreConfig: resetRequests,
			Config:    duplicate,
			ConfigStateChecks: []statecheck.StateCheck{
				expectRequests("POST", "/automations/[^/]+/duplicate", 1),
				acctest.CheckFunc(func() error {
					if !acctest.UsingFake() {
						return nil
					}
					_, orig, _ := fakeAutomation(name)
					id, cp, ok := fakeAutomation(name + " (copy)")
					if !ok || fmt.Sprint(cp["steps"]) != fmt.Sprint(orig["steps"]) {
						return fmt.Errorf("copy = %v, want the same steps as %v", cp, orig)
					}
					// The copy is not managed by Terraform; remove it.
					acctest.Fake().Delete(fakeresend.AutomationsCollection, id)
					return nil
				}),
			},
		},
	)
}

func TestAccAutomationDuplicateAction_missing(t *testing.T) {
	actionCase(t, resource.TestStep{
		Config:      trigger("copy", "action.resend_automation_duplicate.test") + actionConfig("duplicate", `"d91cd9bd-1176-453e-8fc1-35364d380206"`),
		ExpectError: regexp.MustCompile(`Duplicating automation`),
	})
}
