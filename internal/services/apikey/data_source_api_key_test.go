package apikey_test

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

func TestAccAPIKeyDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_api_key.by_id", "data.resend_api_key.by_name"} {
		for _, attr := range []string{"id", "name", "created_at", "last_used_at"} {
			checks = append(checks, statecheck.CompareValuePairs(keyAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, "") + `
data "resend_api_key" "by_id" {
  id = resend_api_key.test.id
}

data "resend_api_key" "by_name" {
  name = resend_api_key.test.name
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

func TestAccAPIKeyDataSource_errors(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_api_key" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_api_key" "both" {
  id   = "d91cd9bd-1176-453e-8fc1-35364d380206"
  name = "example"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_api_key" "missing" { name = "tfacc-does-not-exist" }`,
				ExpectError: regexp.MustCompile(`No Resend API key is named`),
			},
			{
				Config:      `data "resend_api_key" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend API key has the ID`),
			},
			{
				// Names are not unique; a name that matches two keys is an error.
				Config: `
resource "resend_api_key" "a" { name = "` + name + `" }
resource "resend_api_key" "b" { name = "` + name + `" }

data "resend_api_key" "dup" {
  name       = "` + name + `"
  depends_on = [resend_api_key.a, resend_api_key.b]
}
`,
				ExpectError: regexp.MustCompile(`More than one Resend API key is named`),
			},
		},
	})
}

func TestAccAPIKeysDataSource_basic(t *testing.T) {
	name := acctest.RandomName(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: keyConfig(name, "") + `
data "resend_api_keys" "all" {
  depends_on = [resend_api_key.test]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					// Newest first, so the new key leads.
					statecheck.ExpectKnownValue("data.resend_api_keys.all", tfjsonpath.New("api_keys"), knownvalue.ListPartial(map[int]knownvalue.Check{
						0: knownvalue.ObjectPartial(map[string]knownvalue.Check{
							"name":         knownvalue.StringExact(name),
							"id":           knownvalue.NotNull(),
							"created_at":   knownvalue.NotNull(),
							"last_used_at": knownvalue.Null(),
						}),
					})),
				},
			},
		},
	})
}
