package automation_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccAutomationDataSource_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_automation.by_id", "data.resend_automation.by_name"} {
		for _, a := range []string{"id", "name", "enabled", "steps", "connections", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(automationAddr, tfjsonpath.New(a), ds, tfjsonpath.New(a), same))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.automation(name, threeSteps, threeConnections, "") + `
data "resend_automation" "by_id" {
  id = resend_automation.test.id
}

data "resend_automation" "by_name" {
  name = resend_automation.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccAutomationDataSource_errors(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_automation" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config:      `data "resend_automation" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend automation has the name`),
			},
			{
				Config:      `data "resend_automation" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend automation has the ID`),
			},
			{
				Config: c.basic(name) + fmt.Sprintf(`
resource "resend_automation" "other" {
  name        = %q
  steps       = %s
  connections = %s
}

data "resend_automation" "dup" {
  name       = %q
  depends_on = [resend_automation.test, resend_automation.other]
}
`, name, twoSteps, oneConnection, name),
				ExpectError: regexp.MustCompile(`Ambiguous automation name`),
			},
		},
	})
}

func TestAccAutomationsDataSource_basic(t *testing.T) {
	c := newConfig(t)
	name := acctest.RandomName(t)
	item := knownvalue.ObjectExact(map[string]knownvalue.Check{
		"id":         knownvalue.NotNull(),
		"name":       str(name),
		"status":     str("enabled"),
		"created_at": knownvalue.NotNull(),
		"updated_at": knownvalue.NotNull(),
	})
	checks := []statecheck.StateCheck{
		attr("data.resend_automations.all", "automations", knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks,
			attr("data.resend_automations.all", "automations", knownvalue.ListExact([]knownvalue.Check{item})),
			attr("data.resend_automations.enabled", "automations", knownvalue.ListExact([]knownvalue.Check{item})),
			attr("data.resend_automations.disabled", "automations", knownvalue.ListExact([]knownvalue.Check{})),
		)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: c.automation(name, twoSteps, oneConnection, "  enabled = true") + `
data "resend_automations" "all" {
  depends_on = [resend_automation.test]
}

data "resend_automations" "enabled" {
  status     = "enabled"
  depends_on = [resend_automation.test]
}

data "resend_automations" "disabled" {
  status     = "disabled"
  depends_on = [resend_automation.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccAutomationsDataSource_invalidStatus(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_automations" "bad" { status = "paused" }`,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}

// TestAccAutomationRunsDataSource_basic lists runs, which the fake adds as a
// sent event would start them.
func TestAccAutomationRunsDataSource_basic(t *testing.T) {
	acctest.SkipIfReal(t, "adds runs through the fake")
	c := newConfig(t)
	name := acctest.RandomName(t)
	runs := `
data "resend_automation_runs" "all" {
  automation_id = resend_automation.test.id
}

data "resend_automation_runs" "finished" {
  automation_id = resend_automation.test.id
  status        = ["completed", "failed"]
}
`
	run := func(status string, completed knownvalue.Check) knownvalue.Check {
		return knownvalue.ObjectExact(map[string]knownvalue.Check{
			"id": knownvalue.NotNull(), "status": str(status), "started_at": knownvalue.NotNull(),
			"completed_at": completed, "created_at": knownvalue.NotNull(),
		})
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: c.basic(name)},
			{
				PreConfig: func() {
					id := fakeAutomationID(t, name)
					acctest.Fake().AddAutomationRun(id, "completed")
					acctest.Fake().AddAutomationRun(id, "failed")
					acctest.Fake().AddAutomationRun(id, "running")
				},
				Config: c.basic(name) + runs,
				ConfigStateChecks: []statecheck.StateCheck{
					// Newest first.
					attr("data.resend_automation_runs.all", "runs", knownvalue.ListExact([]knownvalue.Check{
						run("running", knownvalue.Null()), run("failed", knownvalue.NotNull()), run("completed", knownvalue.NotNull()),
					})),
					attr("data.resend_automation_runs.finished", "runs", knownvalue.ListSizeExact(2)),
				},
			},
		},
	})
}

func TestAccAutomationRunsDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_automation_runs" "missing" { automation_id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend automation has the ID`),
			},
			{
				Config: `
data "resend_automation_runs" "bad" {
  automation_id = "d91cd9bd-1176-453e-8fc1-35364d380206"
  status        = ["done"]
}
`,
				ExpectError: regexp.MustCompile(`value must be one of`),
			},
		},
	})
}
