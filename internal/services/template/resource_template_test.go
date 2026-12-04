package template_test

import (
	"context"
	"errors"
	"fmt"
	"regexp"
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

const tplAddr = "resend_template.test"

var (
	updateAction = []plancheck.PlanCheck{plancheck.ExpectResourceAction(tplAddr, plancheck.ResourceActionUpdate)}
	emptyPlan    = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

func TestAccTemplate_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, `
  from     = "Acme <hello@example.com>"
  subject  = "Hello"
  reply_to = ["support@example.com", "help@example.com"]`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("name"), str(name)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("alias"), str(name)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("from"), str("Acme <hello@example.com>")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), str("Hello")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("reply_to"), knownvalue.ListExact([]knownvalue.Check{
						str("support@example.com"), str("help@example.com"),
					})),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("html"), str(defaultHTML)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("text"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{"key": str("NAME"), "type": str("string"), "fallback_value": str("friend")}),
					})),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("publish"), knownvalue.Bool(true)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("current_version_id"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("published_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("created_at"), knownvalue.NotNull()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("updated_at"), knownvalue.NotNull()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccTemplate_minimal checks that a template without any optional
// attribute has no perpetual diff, whatever the API returns for them.
func TestAccTemplate_minimal(t *testing.T) {
	name := acctest.RandomName(t)
	cfg := `
resource "resend_template" "test" {
  name = "` + name + `"
  html = "<p>Hi</p>"
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("alias"), knownvalue.Null()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("from"), knownvalue.Null()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), knownvalue.Null()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("reply_to"), knownvalue.Null()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables"), knownvalue.Null()),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

// TestAccTemplate_emptyLists checks that empty reply_to and variables are
// kept as they are written, not turned into null.
func TestAccTemplate_emptyLists(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "resend_template" "test" {
  name      = "` + name + `"
  html      = "<p>Hi</p>"
  reply_to  = []
  variables = []
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("reply_to"), knownvalue.ListSizeExact(0)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables"), knownvalue.ListSizeExact(0)),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
		},
	})
}

// TestAccTemplate_identity checks the resource identity and import by
// identity, which need Terraform 1.12.
func TestAccTemplate_identity(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_12_0)},
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, ""),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectIdentity(tplAddr, map[string]knownvalue.Check{"id": knownvalue.NotNull()}),
					statecheck.ExpectIdentityValueMatchesState(tplAddr, tfjsonpath.New("id")),
				},
			},
			{
				ResourceName:    tplAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithResourceIdentity,
			},
		},
	})
}

func TestAccTemplate_update(t *testing.T) {
	name, renamed := acctest.RandomName(t), acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	step := func(cfg string, checks ...statecheck.StateCheck) resource.TestStep {
		return resource.TestStep{
			PreConfig:        resetRequests,
			Config:           cfg,
			ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: append([]statecheck.StateCheck{
				sameID.AddStateValue(tplAddr, tfjsonpath.New("id")),
				// One change is one PATCH and one publish, and the template is
				// published afterwards.
				expectRequests("PATCH", "/templates/[^/]+", 1),
				expectRequests("POST", "/templates/[^/]+/publish", 1),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
			}, checks...),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, `  subject = "One"`),
				ConfigStateChecks: []statecheck.StateCheck{
					sameID.AddStateValue(tplAddr, tfjsonpath.New("id")),
				},
			},
			step(templateConfig(renamed, `  subject = "One"`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("name"), str(renamed)),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("alias"), str(renamed))),
			step(templateConfig(renamed, `  subject = "Two"`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), str("Two"))),
			step(templateConfig(renamed, `
  subject  = "Two"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com"]`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("from"), str("Acme <hello@example.com>")),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("reply_to"), knownvalue.ListExact([]knownvalue.Check{str("a@example.com")}))),
			step(templateConfig(renamed, `
  subject  = "Two"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com", "b@example.com"]`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("reply_to"), knownvalue.ListSizeExact(2))),
			// html changes: the generated text follows.
			step(templateConfig(renamed, `
  subject  = "Two"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com", "b@example.com"]
  html     = "<h1>Welcome {{{NAME}}}</h1>"`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("html"), str("<h1>Welcome {{{NAME}}}</h1>")),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("text"), knownvalue.StringRegexp(regexp.MustCompile(`Welcome`)))),
			step(templateConfig(renamed, `
  subject  = "Two"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com", "b@example.com"]
  html     = "<h1>Welcome {{{NAME}}} {{{CITY}}}</h1>"
  variables = [
    { key = "NAME", type = "string", fallback_value = "friend" },
    { key = "CITY", type = "string" },
  ]`),
				statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables"), knownvalue.ListSizeExact(2))),
		},
	})
}

// bareConfig is a resend_template "test" with a name and the default HTML
// only, plus extra arguments (which must declare the variables the HTML uses).
func bareConfig(name, extra string) string {
	return `
resource "resend_template" "test" {
  name = "` + name + `"
  html = "` + defaultHTML + `"
` + extra + `
}
`
}

// TestAccTemplate_clearing checks that removing an optional attribute is an
// in-place update that clears it at the API, one attribute at a time.
func TestAccTemplate_clearing(t *testing.T) {
	name := acctest.RandomName(t)
	sameID := statecheck.CompareValue(compare.ValuesSame())
	null := func(attrs ...string) []statecheck.StateCheck {
		checks := []statecheck.StateCheck{sameID.AddStateValue(tplAddr, tfjsonpath.New("id"))}
		for _, a := range attrs {
			checks = append(checks, statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New(a), knownvalue.Null()))
		}
		return checks
	}
	step := func(cfg string, attrs ...string) resource.TestStep {
		return resource.TestStep{
			Config:            cfg,
			ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			ConfigStateChecks: null(attrs...),
		}
	}
	const vars = `  variables = [{ key = "NAME", type = "string", fallback_value = "friend" }]`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: bareConfig(name, `
  alias    = "`+name+`"
  subject  = "Hello"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com"]
`+vars),
				ConfigStateChecks: []statecheck.StateCheck{sameID.AddStateValue(tplAddr, tfjsonpath.New("id"))},
			},
			step(bareConfig(name, `
  alias    = "`+name+`"
  from     = "Acme <hello@example.com>"
  reply_to = ["a@example.com"]
`+vars), "subject"),
			step(bareConfig(name, `
  alias   = "`+name+`"
  from    = "Acme <hello@example.com>"
`+vars), "subject", "reply_to"),
			step(bareConfig(name, `
  alias = "`+name+`"
`+vars), "subject", "reply_to", "from"),
			step(bareConfig(name, vars), "subject", "reply_to", "from", "alias"),
			step(bareConfig(name, ""), "subject", "reply_to", "from", "alias", "variables"),
		},
	})
}

// TestAccTemplate_unknownOptionalIsUpdate checks that an attribute that is
// unknown at plan time, because it comes from another resource, makes an
// update, not a replacement.
func TestAccTemplate_unknownOptionalIsUpdate(t *testing.T) {
	name := acctest.RandomName(t)
	cfg := func(subject string) string {
		return `
resource "terraform_data" "subject" {
  input = "` + subject + `"
}
` + bareConfig(name, `
  subject = terraform_data.subject.output
  variables = [{ key = "NAME", type = "string" }]`)
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: cfg("one")},
			{
				Config:           cfg("two"),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), str("two")),
				},
			},
		},
	})
}

// TestAccTemplate_managedText checks that a text set in the configuration is
// sent and kept, and that removing it keeps the text.
func TestAccTemplate_managedText(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, `  text = "Hello in plain text"`),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("text"), str("Hello in plain text")),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				Config:           templateConfig(name, `  text = "Changed"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("text"), str("Changed")),
				},
			},
			{
				// Not setting it any more is not a change.
				Config:   templateConfig(name, ""),
				PlanOnly: true,
			},
			{
				Config:           templateConfig(name, `  text = ""`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("text"), str("")),
				},
			},
		},
	})
}

func TestAccTemplate_import(t *testing.T) {
	name := acctest.RandomName(t)
	cfg := templateConfig(name, `
  subject  = "Hello"
  reply_to = ["a@example.com"]`)
	aliasID := func(*terraform.State) (string, error) { return name, nil }
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		// Import blocks need Terraform 1.5.
		TerraformVersionChecks: []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: cfg},
			{
				ResourceName:      tplAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateVerify: true,
			},
			{
				ResourceName:    tplAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
			{
				// The alias is a natural key.
				ResourceName:      tplAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportCommandWithID,
				ImportStateIdFunc: aliasID,
				ImportStateVerify: true,
			},
			{
				ResourceName:      tplAddr,
				ImportState:       true,
				ImportStateKind:   resource.ImportBlockWithID,
				ImportStateIdFunc: aliasID,
			},
			{
				ResourceName:    tplAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportCommandWithID,
				ImportStateId:   "tfacc-no-such-template",
				ExpectError:     regexp.MustCompile(`not found`),
			},
		},
	})
}

func TestAccTemplate_generateConfig(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, `
  subject  = "Hello"
  reply_to = ["a@example.com"]`),
			},
			{
				ResourceName:    tplAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
				GenerateConfig:  true,
			},
		},
	})
}

func TestAccTemplate_disappears(t *testing.T) {
	acctest.SkipIfReal(t, "deletes the template behind Terraform's back through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: templateConfig(name, "")},
			{
				PreConfig: func() {
					if !acctest.Fake().Delete(fakeresend.TemplatesCollection, fakeTemplateID(t, name)) {
						t.Fatalf("template %s not found in the fake", name)
					}
				},
				Config: templateConfig(name, ""),
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{plancheck.ExpectResourceAction(tplAddr, plancheck.ResourceActionCreate)},
				},
			},
		},
	})
}

// TestAccTemplate_dashboardEditRepublishes checks that when the template
// gains unpublished versions behind Terraform's back, the next apply is an
// update that only publishes, after which the plan is empty.
func TestAccTemplate_dashboardEditRepublishes(t *testing.T) {
	acctest.SkipIfReal(t, "edits the template directly in the fake")
	name := acctest.RandomName(t)
	cfg := templateConfig(name, "")
	versionChanged := statecheck.CompareValue(compare.ValuesDiffer())
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: cfg,
				ConfigStateChecks: []statecheck.StateCheck{
					versionChanged.AddStateValue(tplAddr, tfjsonpath.New("current_version_id")),
				},
			},
			{
				PreConfig: func() {
					if !acctest.Fake().Patch(fakeresend.TemplatesCollection, fakeTemplateID(t, name), map[string]any{"has_unpublished_versions": true}) {
						t.Fatalf("template %s not found in the fake", name)
					}
					resetRequests()
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply:             updateAction,
					PostApplyPostRefresh: emptyPlan,
				},
				ConfigStateChecks: []statecheck.StateCheck{
					// The apply only publishes: it does not PATCH.
					expectRequests("PATCH", "/templates/[^/]+", 0),
					expectRequests("POST", "/templates/[^/]+/publish", 1),
					versionChanged.AddStateValue(tplAddr, tfjsonpath.New("current_version_id")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
				},
			},
			{Config: cfg, PlanOnly: true},
		},
	})
}

// TestAccTemplate_publishFalseLeavesDraft checks that with publish = false the
// provider only saves drafts, and that publish can be turned on and off.
func TestAccTemplate_publishFalseLeavesDraft(t *testing.T) {
	name := acctest.RandomName(t)
	draft := templateConfig(name, "  publish = false")
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: resetRequests,
				Config:    draft,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("publish"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("draft")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("published_at"), knownvalue.Null()),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(true)),
					expectRequests("POST", "/templates/[^/]+/publish", 0),
				},
				// A draft is what was asked for: no further changes planned.
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			{
				// Changing a draft saves it and leaves it a draft.
				PreConfig:        resetRequests,
				Config:           templateConfig(name, "  publish = false\n  subject = \"Draft subject\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("draft")),
					expectRequests("PATCH", "/templates/[^/]+", 1),
					expectRequests("POST", "/templates/[^/]+/publish", 0),
				},
			},
			{
				// Turning publish on publishes, without changing the template.
				PreConfig:        resetRequests,
				Config:           templateConfig(name, "  subject = \"Draft subject\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("published_at"), knownvalue.NotNull()),
					expectRequests("PATCH", "/templates/[^/]+", 0),
					expectRequests("POST", "/templates/[^/]+/publish", 1),
				},
			},
			{
				// And back: only the flag changes, and nothing is sent.
				PreConfig:        resetRequests,
				Config:           templateConfig(name, "  publish = false\n  subject = \"Draft subject\""),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
					expectRequests("PATCH", "/templates/[^/]+", 0),
					expectRequests("POST", "/templates/[^/]+/publish", 0),
				},
			},
		},
	})
}

// naturalFallbacks has a fallback_value of every type, written as the API's
// JSON reads back (objects and tuples), so that it also matches an import.
const naturalFallbacks = `
  html = "<p>{{{S}}} {{{N}}} {{{F}}} {{{B}}} {{{O}}} {{{L}}} {{{NOFB}}}</p>"
  variables = [
    { key = "S", type = "string", fallback_value = "hi" },
    { key = "N", type = "number", fallback_value = 42 },
    { key = "F", type = "number", fallback_value = 1.5 },
    { key = "B", type = "boolean", fallback_value = false },
    { key = "O", type = "object", fallback_value = { a = 1, b = ["x", true] } },
    { key = "L", type = "list", fallback_value = [1, "two", { three = 3 }] },
    { key = "NOFB", type = "string" },
  ]`

// allFallbacks adds a map and a list, which read back as an object and a
// tuple but must not differ from the configuration.
const allFallbacks = `
  html = "<p>{{{S}}} {{{N}}} {{{F}}} {{{B}}} {{{O}}} {{{L}}} {{{NOFB}}} {{{M}}} {{{TL}}}</p>"
  variables = [
    { key = "S", type = "string", fallback_value = "hi" },
    { key = "N", type = "number", fallback_value = 42 },
    { key = "F", type = "number", fallback_value = 1.5 },
    { key = "B", type = "boolean", fallback_value = false },
    { key = "O", type = "object", fallback_value = { a = 1, b = ["x", true] } },
    { key = "L", type = "list", fallback_value = [1, "two", { three = 3 }] },
    { key = "NOFB", type = "string" },
    { key = "M", type = "object", fallback_value = tomap({ x = "y" }) },
    { key = "TL", type = "list", fallback_value = tolist(["a", "b"]) },
  ]`

// TestAccTemplate_variableFallbackTypes checks that a fallback_value of every
// type is sent as the right JSON, read back as what was written (no diff),
// and that one that does not match its type is rejected.
func TestAccTemplate_variableFallbackTypes(t *testing.T) {
	name := acctest.RandomName(t)
	fallback := func(i int, check knownvalue.Check) statecheck.StateCheck {
		return statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables").AtSliceIndex(i).AtMapKey("fallback_value"), check)
	}
	mismatch := func(typ, value, got string) resource.TestStep {
		return resource.TestStep{
			Config: templateConfig(name, `
  variables = [{ key = "NAME", type = "`+typ+`", fallback_value = `+value+` }]`),
			ExpectError: regexp.MustCompile(`(?s)Fallback value does not match.*type "` + typ + `", but its\s+fallback_value is a ` + got),
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			mismatch("string", "42", "number"),
			mismatch("number", `"42"`, "string"),
			mismatch("boolean", `"true"`, "string"),
			mismatch("object", `["a"]`, "list"),
			mismatch("list", `{ a = 1 }`, "object"),
			mismatch("string", `true`, "boolean"),
			{
				Config: templateConfig(name, allFallbacks),
				ConfigStateChecks: []statecheck.StateCheck{
					fallback(0, str("hi")),
					fallback(1, knownvalue.Int64Exact(42)),
					fallback(2, knownvalue.Float64Exact(1.5)),
					fallback(3, knownvalue.Bool(false)),
					fallback(4, knownvalue.ObjectExact(map[string]knownvalue.Check{
						"a": knownvalue.Int64Exact(1),
						"b": knownvalue.ListExact([]knownvalue.Check{str("x"), knownvalue.Bool(true)}),
					})),
					fallback(5, knownvalue.ListExact([]knownvalue.Check{
						knownvalue.Int64Exact(1), str("two"),
						knownvalue.ObjectExact(map[string]knownvalue.Check{"three": knownvalue.Int64Exact(3)}),
					})),
					fallback(7, knownvalue.ObjectExact(map[string]knownvalue.Check{"x": str("y")})),
					fallback(8, knownvalue.ListExact([]knownvalue.Check{str("a"), str("b")})),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("variables").AtSliceIndex(6), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"key": str("NOFB"), "type": str("string"),
					})),
				},
				ConfigPlanChecks: resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
			},
			// A fallback changes in place, to another type.
			{
				Config: templateConfig(name, `
  variables = [{ key = "NAME", type = "number", fallback_value = 7 }]`),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{fallback(0, knownvalue.Int64Exact(7))},
			},
			{
				Config: templateConfig(name, `
  variables = [{ key = "NAME", type = "object", fallback_value = { first = "A", last = "B" } }]`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
			},
			// Values only known at apply are checked then.
			{
				Config: `
resource "terraform_data" "v" {
  input = "from-apply"
}
` + templateConfig(name, `
  variables = [{ key = "NAME", type = "string", fallback_value = terraform_data.v.output }]`),
				ConfigPlanChecks:  resource.ConfigPlanChecks{PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{fallback(0, str("from-apply"))},
			},
		},
	})
}

// TestAccTemplate_importFallbackTypes checks that fallbacks of every type are
// read as an import sees them, without a diff against the configuration.
func TestAccTemplate_importFallbackTypes(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   []tfversion.TerraformVersionCheck{tfversion.SkipBelow(tfversion.Version1_5_0)},
		Steps: []resource.TestStep{
			{Config: templateConfig(name, naturalFallbacks)},
			{
				ResourceName:    tplAddr,
				ImportState:     true,
				ImportStateKind: resource.ImportBlockWithID,
			},
		},
	})
}

func TestAccTemplate_validation(t *testing.T) {
	name := acctest.RandomName(t)
	cases := map[string]struct{ extra, err string }{
		"unknown variable type": {`variables = [{ key = "A", type = "date" }]`, `must be one of`},
		"empty key":             {`variables = [{ key = "", type = "string" }]`, `at least 1`},
		"empty subject":         {`subject = ""`, `at least 1`},
		"empty reply_to entry":  {`reply_to = [""]`, `at least 1`},
	}
	var steps []resource.TestStep
	for _, c := range cases {
		steps = append(steps, resource.TestStep{Config: templateConfig(name, "  "+c.extra), ExpectError: regexp.MustCompile(c.err)})
	}
	steps = append(steps,
		resource.TestStep{Config: `resource "resend_template" "test" { name = "x" }`, ExpectError: regexp.MustCompile(`html`)},
		resource.TestStep{Config: `resource "resend_template" "test" { html = "x" }`, ExpectError: regexp.MustCompile(`name`)},
	)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps:                    steps,
	})
}

// TestAccTemplate_createPublishFails checks the state of a template whose
// publish fails after it was created: it exists as a draft with unpublished
// versions, which is what state says, and Terraform replaces the tainted
// resource, publishing the new one.
func TestAccTemplate_createPublishFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	cfg := templateConfig(name, "")
	count := func() int {
		n := 0
		for _, o := range acctest.Fake().Collection(fakeresend.TemplatesCollection).List() {
			if o["name"] == name {
				n++
			}
		}
		return n
	}
	var firstID string
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					acctest.Fake().FailNext("POST", "/templates/", 422, nil, failBody)
				},
				Config:      cfg,
				ExpectError: regexp.MustCompile(`Publishing the new template`),
			},
			{
				PreConfig: func() {
					if n := count(); n != 1 {
						t.Fatalf("%d templates after the failed create, want the 1 that was created", n)
					}
					firstID = fakeTemplateID(t, name)
					tpl, _ := acctest.Fake().Collection(fakeresend.TemplatesCollection).Get(firstID)
					if tpl["status"] != "draft" || tpl["has_unpublished_versions"] != true {
						t.Fatalf("template after the failed publish = %v, want an unpublished draft", tpl)
					}
				},
				Config: cfg,
				ConfigPlanChecks: resource.ConfigPlanChecks{
					PreApply: []plancheck.PlanCheck{
						plancheck.ExpectResourceAction(tplAddr, plancheck.ResourceActionDestroyBeforeCreate),
						// The tainted resource's saved state says what the API holds.
						priorState{tplAddr, map[string]any{"status": "draft", "has_unpublished_versions": true}},
					},
				},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
					acctest.CheckFunc(func() error {
						if n := count(); n != 1 {
							return errors.New("want exactly one template with the name after the replacement")
						}
						if fakeTemplateID(t, name) == firstID {
							return errors.New("the tainted template was not replaced")
						}
						return nil
					}),
				},
			},
		},
	})
}

// TestAccTemplate_updatePublishFails checks that when publishing fails after
// an update, the update is saved, state says the template has unpublished
// versions, and the next apply only publishes.
func TestAccTemplate_updatePublishFails(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	changed := templateConfig(name, `  subject = "Changed"`)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: templateConfig(name, `  subject = "Original"`)},
			{
				PreConfig: func() {
					acctest.Fake().FailNext("POST", "/templates/", 422, nil, failBody)
				},
				Config:      changed,
				ExpectError: regexp.MustCompile(`Publishing template`),
			},
			{
				// The refresh before the plan shows the saved draft.
				PreConfig: func() {
					tpl, _ := acctest.Fake().Collection(fakeresend.TemplatesCollection).Get(fakeTemplateID(t, name))
					if tpl["subject"] != "Changed" || tpl["has_unpublished_versions"] != true {
						t.Fatalf("template after the failed publish = %v, want the change saved and unpublished", tpl)
					}
					resetRequests()
				},
				Config:           changed,
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction, PostApplyPostRefresh: emptyPlan},
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("PATCH", "/templates/[^/]+", 0),
					expectRequests("POST", "/templates/[^/]+/publish", 1),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), str("Changed")),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("published")),
				},
			},
		},
	})
}

// TestAccTemplate_updateRejected checks that an update the API rejects changes
// nothing, and that the same apply works afterwards.
func TestAccTemplate_updateRejected(t *testing.T) {
	acctest.SkipIfReal(t, "injects a failure through the fake")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{Config: templateConfig(name, `  subject = "Original"`)},
			{
				PreConfig: func() {
					acctest.Fake().FailNext("PATCH", "/templates/", 422, nil, failBody)
				},
				Config:      templateConfig(name, `  subject = "Changed"`),
				ExpectError: regexp.MustCompile(`Updating template`),
			},
			{
				// Nothing was saved; the same apply works.
				Config:           templateConfig(name, `  subject = "Changed"`),
				ConfigPlanChecks: resource.ConfigPlanChecks{PreApply: updateAction},
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("subject"), str("Changed")),
				},
			},
		},
	})
}

func TestAccTemplate_duplicateAlias(t *testing.T) {
	acctest.SkipIfReal(t, "the real API's response to a clashing alias is not pinned down")
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, "") + `
resource "resend_template" "clash" {
  name  = "` + name + `-clash"
  alias = "` + name + `"
  html  = "<p>x</p>"

  # Created second, so that it is the one that clashes.
  depends_on = [resend_template.test]
}
`,
				ExpectError: regexp.MustCompile(`Creating template`),
			},
		},
	})
}

// priorState is a plan check that the resource's prior state (as saved before
// the plan) has the given attribute values.
type priorState struct {
	addr string
	want map[string]any
}

func (c priorState) CheckPlan(_ context.Context, req plancheck.CheckPlanRequest, resp *plancheck.CheckPlanResponse) {
	for _, rc := range req.Plan.ResourceChanges {
		if rc.Address != c.addr {
			continue
		}
		before, _ := rc.Change.Before.(map[string]any)
		for k, v := range c.want {
			if before[k] != v {
				resp.Error = fmt.Errorf("prior state %s = %v, want %v", k, before[k], v)
				return
			}
		}
		return
	}
	resp.Error = fmt.Errorf("no planned change for %s", c.addr)
}

// TestAccTemplate_applyTimeFallbackMismatch checks that a fallback that is
// only known at apply time is checked against its type then.
func TestAccTemplate_applyTimeFallbackMismatch(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
resource "terraform_data" "v" {
  input = 42
}
` + templateConfig(name, `
  variables = [{ key = "NAME", type = "string", fallback_value = terraform_data.v.output }]`),
				ExpectError: regexp.MustCompile(`(?s)Fallback value does not match.*type "string", but its\s+fallback_value is a number`),
			},
		},
	})
}
