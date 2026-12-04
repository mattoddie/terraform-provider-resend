package contactproperty_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccContactPropertiesDataSource_basic(t *testing.T) {
	key := randomKey(t)
	const ds = "data.resend_contact_properties.all"
	// Against the real API the account holds other properties too.
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("contact_properties"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("contact_properties"), knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":             knownvalue.NotNull(),
				"key":            str(key),
				"type":           str("number"),
				"fallback_value": knownvalue.Float64Exact(3),
				"created_at":     knownvalue.NotNull(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "number", `  fallback_value = 3`) + `
data "resend_contact_properties" "all" {
  depends_on = [resend_contact_property.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}
