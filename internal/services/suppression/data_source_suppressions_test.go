package suppression_test

import (
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func TestAccSuppressionsDataSource_basic(t *testing.T) {
	email := testEmail(t)
	const ds = "data.resend_suppressions.all"
	// Against the real API the account holds other suppressions too.
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("suppressions"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		checks = append(checks, statecheck.ExpectKnownValue(ds, tfjsonpath.New("suppressions"), knownvalue.ListExact([]knownvalue.Check{
			knownvalue.ObjectExact(map[string]knownvalue.Check{
				"id":         knownvalue.NotNull(),
				"email":      str(email),
				"origin":     str("manual"),
				"source_id":  knownvalue.Null(),
				"created_at": knownvalue.NotNull(),
			}),
		})))
	}
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: suppressionConfig(email) + `
data "resend_suppressions" "all" {
  depends_on = [resend_suppression.test]
}
`,
				ConfigStateChecks: checks,
			},
		},
	})
}

// TestAccSuppressionsDataSource_origin checks the origin filter.
func TestAccSuppressionsDataSource_origin(t *testing.T) {
	acctest.SkipIfReal(t, "seeds a bounce suppression through the fake")
	email, bounced := testEmail(t), testEmail(t)
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				PreConfig: func() {
					id := acctest.Fake().Collection(fakeresend.SuppressionsCollection).Create(map[string]any{
						"email": bounced, "origin": "bounce", "source_id": "4ef9a417-02e9-4d39-ad75-9611e0fcc33c",
						"created_at": "2026-01-01 00:00:00+00",
					})
					t.Cleanup(func() { acctest.Fake().Delete(fakeresend.SuppressionsCollection, id) })
				},
				Config: suppressionConfig(email) + `
data "resend_suppressions" "bounces" {
  origin     = "bounce"
  depends_on = [resend_suppression.test]
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_suppressions.bounces", tfjsonpath.New("suppressions"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"id":         knownvalue.NotNull(),
							"email":      str(bounced),
							"origin":     str("bounce"),
							"source_id":  str("4ef9a417-02e9-4d39-ad75-9611e0fcc33c"),
							"created_at": str("2026-01-01 00:00:00+00"),
						}),
					})),
				},
			},
		},
	})
}

func TestAccSuppressionsDataSource_invalidOrigin(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_suppressions" "bad" { origin = "spam" }`,
				ExpectError: regexp.MustCompile(`(?s)origin\s+value\s+must\s+be\s+one\s+of`),
			},
		},
	})
}
