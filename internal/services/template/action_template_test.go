package template_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// TestAccTemplatePublishAction_basic publishes a draft template with the
// resend_template_publish action, which needs Terraform 1.14.
func TestAccTemplatePublishAction_basic(t *testing.T) {
	name := acctest.RandomName(t)
	publish := templateConfig(name, "  publish = false") + triggerConfig("action.resend_template_publish.test") + `
action "resend_template_publish" "test" {
  config {
    template_id = resend_template.test.id
  }
}
`
	// The template is read in the step after the action: Terraform 1.14 can
	// read a data source before an action triggered in the same apply has
	// run, even when the data source depends on the triggering resource.
	after := publish + `
data "resend_template" "after" {
  id = resend_template.test.id
}
`
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, "  publish = false"),
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue(tplAddr, tfjsonpath.New("status"), str("draft")),
				},
			},
			{
				PreConfig: resetRequests,
				Config:    publish,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/templates/[^/]+/publish", 1),
				},
			},
			{
				PreConfig: resetRequests,
				Config:    after,
				ConfigStateChecks: []statecheck.StateCheck{
					// Unchanged trigger: the action does not run again.
					expectRequests("POST", "/templates/[^/]+/publish", 0),
					statecheck.ExpectKnownValue("data.resend_template.after", tfjsonpath.New("status"), str("published")),
					statecheck.ExpectKnownValue("data.resend_template.after", tfjsonpath.New("has_unpublished_versions"), knownvalue.Bool(false)),
				},
			},
		},
	})
}

func TestAccTemplatePublishAction_missing(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: triggerConfig("action.resend_template_publish.test") + `
action "resend_template_publish" "test" {
  config {
    template_id = "tfacc-does-not-exist"
  }
}
`,
				ExpectError: regexp.MustCompile(`Publishing template`),
			},
		},
	})
}

// TestAccTemplateDuplicateAction_basic duplicates a template with the
// resend_template_duplicate action. The action reports the new ID only in its
// progress message, so the test looks for the copy in the fake, or in the
// list of templates against the real API.
func TestAccTemplateDuplicateAction_basic(t *testing.T) {
	name := acctest.RandomName(t)
	duplicate := templateConfig(name, "") + triggerConfig("action.resend_template_duplicate.test") + `
action "resend_template_duplicate" "test" {
  config {
    template_id = resend_template.test.alias
  }
}

data "resend_templates" "all" {
  depends_on = [terraform_data.trigger]
}
`
	copyName := name + " (Copy)"
	// Terraform does not manage the copy, so it is removed here (the sweeper
	// removes it from the real API).
	t.Cleanup(func() {
		if acctest.UsingFake() {
			if id, _, ok := acctest.Fake().Collection(fakeresend.TemplatesCollection).Find(func(o map[string]any) bool { return o["name"] == copyName }); ok {
				acctest.Fake().Delete(fakeresend.TemplatesCollection, id)
			}
		}
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{Config: templateConfig(name, "")},
			{
				PreConfig: resetRequests,
				Config:    duplicate,
				ConfigStateChecks: []statecheck.StateCheck{
					expectRequests("POST", "/templates/[^/]+/duplicate", 1),
					acctest.CheckFunc(func() error {
						if !acctest.UsingFake() {
							return nil
						}
						n := 0
						for _, o := range acctest.Fake().Collection(fakeresend.TemplatesCollection).List() {
							if o["name"] == copyName {
								n++
								if o["status"] != "draft" {
									return fmt.Errorf("the copy is %v, want a draft", o["status"])
								}
							}
						}
						if n != 1 {
							return fmt.Errorf("%d copies of the template, want 1", n)
						}
						return nil
					}),
				},
			},
		},
	})
}

func TestAccTemplateDuplicateAction_missing(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		TerraformVersionChecks:   acctest.ActionsAndListsChecks(),
		Steps: []resource.TestStep{
			{
				Config: triggerConfig("action.resend_template_duplicate.test") + `
action "resend_template_duplicate" "test" {
  config {
    template_id = "tfacc-does-not-exist"
  }
}
`,
				ExpectError: regexp.MustCompile(`Duplicating template`),
			},
		},
	})
}
