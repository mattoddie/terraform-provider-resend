package template_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccTemplatesDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	const ds = "data.resend_templates.all"
	// Against the real API the account holds other templates too.
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("templates"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("templates"), knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":           knownvalue.NotNull(),
				"name":         str(name),
				"alias":        str(name),
				"status":       str("published"),
				"published_at": knownvalue.NotNull(),
				"created_at":   knownvalue.NotNull(),
				"updated_at":   knownvalue.NotNull(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: templateConfig(name, "") + `
data "resend_templates" "all" {
  depends_on = [resend_template.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
