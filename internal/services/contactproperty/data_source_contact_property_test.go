package contactproperty_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccContactPropertyDataSource_basic(t *testing.T) {
	key := randomKey(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_contact_property.by_id", "data.resend_contact_property.by_key"} {
		for _, attr := range []string{"id", "key", "type", "fallback_value", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(propAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("fallback_value"), knownvalue.Float64Exact(7.5)))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "number", `  fallback_value = 7.5`) + `
data "resend_contact_property" "by_id" {
  id = resend_contact_property.test.id
}

data "resend_contact_property" "by_key" {
  key = resend_contact_property.test.key
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

// TestAccContactPropertyDataSource_noFallback checks that a property without a
// fallback has a null fallback_value.
func TestAccContactPropertyDataSource_noFallback(t *testing.T) {
	key := randomKey(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: propertyConfig(key, "string", "") + `
data "resend_contact_property" "by_key" {
  key = resend_contact_property.test.key
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_contact_property.by_key", tfjsonpath.New("fallback_value"), knownvalue.Null()),
					statecheck.ExpectKnownValue("data.resend_contact_property.by_key", tfjsonpath.New("type"), str("string")),
				},
			},
		},
	})
}

func TestAccContactPropertyDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_contact_property" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_contact_property" "both" {
  id  = "d91cd9bd-1176-453e-8fc1-35364d380206"
  key = "city"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_contact_property" "missing" { key = "tfacc_does_not_exist" }`,
				ExpectError: regexp.MustCompile(`No Resend contact property has the key`),
			},
			{
				Config:      `data "resend_contact_property" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend contact property has the ID`),
			},
		},
	})
}
