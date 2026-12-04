package suppression_test

import (
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/compare"
	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccSuppressionDataSource_basic(t *testing.T) {
	email := testEmail(t)
	same := compare.ValuesSame()
	var checks []statecheck.StateCheck
	for _, ds := range []string{"data.resend_suppression.by_id", "data.resend_suppression.by_email"} {
		for _, attr := range []string{"id", "email", "origin", "source_id", "created_at"} {
			checks = append(checks, statecheck.CompareValuePairs(suppressionAddr, tfjsonpath.New(attr), ds, tfjsonpath.New(attr), same))
		}
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("origin"), str("manual")))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email) + `
data "resend_suppression" "by_id" {
  id = resend_suppression.test.id
}

data "resend_suppression" "by_email" {
  email = resend_suppression.test.email
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

// TestAccSuppressionDataSource_mixedCaseEmail checks that an email looked up
// in mixed case is kept as written.
func TestAccSuppressionDataSource_mixedCaseEmail(t *testing.T) {
	email := testEmail(t)
	mixed := strings.ToUpper(email[:1]) + email[1:]
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email) + `
data "resend_suppression" "mixed" {
  email = "` + mixed + `"
  depends_on = [resend_suppression.test]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_suppression.mixed", tfjsonpath.New("email"), str(mixed)),
					statecheck.CompareValuePairs(suppressionAddr, tfjsonpath.New("id"), "data.resend_suppression.mixed", tfjsonpath.New("id"), compare.ValuesSame()),
				},
			},
		},
	})
}

func TestAccSuppressionDataSource_errors(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_suppression" "none" {}`,
				ExpectError: regexp.MustCompile(`Missing Attribute Configuration`),
			},
			{
				Config: `
data "resend_suppression" "both" {
  id    = "d91cd9bd-1176-453e-8fc1-35364d380206"
  email = "a@example.com"
}
`,
				ExpectError: regexp.MustCompile(`Invalid Attribute Combination`),
			},
			{
				Config:      `data "resend_suppression" "missing" { email = "tfacc-not-suppressed@example.com" }`,
				ExpectError: regexp.MustCompile(`No Resend suppression has the email address`),
			},
			{
				Config:      `data "resend_suppression" "missing" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
				ExpectError: regexp.MustCompile(`No Resend suppression has the ID`),
			},
		},
	})
}
