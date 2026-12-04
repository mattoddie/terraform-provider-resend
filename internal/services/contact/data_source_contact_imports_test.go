package contact_test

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

// TestAccContactImportsDataSource_status lists imports of one status. The
// imports are put straight into the fake: only failed and running imports
// show the fields a completed one lacks.
func TestAccContactImportsDataSource_status(t *testing.T) {
	acctest.SkipIfReal(t, "seeds imports through the fake")
	f := acctest.Fake()
	imports := f.Collection(fakeresend.ContactImportsCollection)
	failed := imports.Create(map[string]any{
		"status": "failed", "created_at": "2026-12-01 10:00:00+00", "completed_at": "2026-12-01 10:01:00+00",
		"counts": map[string]any{"total": 4, "created": 1, "updated": 0, "skipped": 0, "failed": 3},
	})
	running := imports.Create(map[string]any{
		"status": "in_progress", "created_at": "2026-12-01 11:00:00+00", "completed_at": nil,
		"counts": map[string]any{"total": 9, "created": 0, "updated": 0, "skipped": 0, "failed": 0},
	})
	t.Cleanup(func() {
		f.Delete(fakeresend.ContactImportsCollection, failed)
		f.Delete(fakeresend.ContactImportsCollection, running)
	})
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config: `
data "resend_contact_imports" "failed" {
  status = "failed"
}

data "resend_contact_imports" "running" {
  status = "in_progress"
}

data "resend_contact_imports" "all" {}

data "resend_contact_imports" "newest" {
  limit = 1
}
`,
				ConfigStateChecks: []statecheck.StateCheck{
					statecheck.ExpectKnownValue("data.resend_contact_imports.failed", tfjsonpath.New("imports"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectExact(map[string]knownvalue.Check{
							"id":           str(failed),
							"status":       str("failed"),
							"created_at":   str("2026-12-01 10:00:00+00"),
							"completed_at": str("2026-12-01 10:01:00+00"),
							"counts": knownvalue.ObjectExact(map[string]knownvalue.Check{
								"total": knownvalue.Int64Exact(4), "created": knownvalue.Int64Exact(1), "updated": knownvalue.Int64Exact(0),
								"skipped": knownvalue.Int64Exact(0), "failed": knownvalue.Int64Exact(3),
							}),
						}),
					})),
					// Other tests may leave imports in progress; this one is the newest.
					statecheck.ExpectKnownValue("data.resend_contact_imports.running", tfjsonpath.New("imports").AtSliceIndex(0), knownvalue.ObjectExact(map[string]knownvalue.Check{
						"id":           str(running),
						"status":       str("in_progress"),
						"created_at":   str("2026-12-01 11:00:00+00"),
						"completed_at": knownvalue.Null(),
						"counts":       knownvalue.Null(),
					})),
					// Newest first.
					statecheck.ExpectKnownValue("data.resend_contact_imports.all", tfjsonpath.New("imports").AtSliceIndex(0).AtMapKey("id"), str(running)),
					statecheck.ExpectKnownValue("data.resend_contact_imports.all", tfjsonpath.New("imports").AtSliceIndex(1).AtMapKey("id"), str(failed)),
					// limit reads only the newest.
					statecheck.ExpectKnownValue("data.resend_contact_imports.newest", tfjsonpath.New("imports"), knownvalue.ListExact([]knownvalue.Check{
						knownvalue.ObjectPartial(map[string]knownvalue.Check{"id": str(running)}),
					})),
				},
			},
		},
	})
}

func TestAccContactImportsDataSource_invalidStatus(t *testing.T) {
	resource.Test(t, resource.TestCase{
		PreCheck:                 func() { acctest.PreCheck(t) },
		ProtoV6ProviderFactories: acctest.ProtoV6ProviderFactories,
		Steps: []resource.TestStep{
			{
				Config:      `data "resend_contact_imports" "bad" { status = "done" }`,
				ExpectError: regexp.MustCompile(`(?s)status\s+value\s+must\s+be\s+one\s+of`),
			},
			{
				Config:      `data "resend_contact_imports" "bad" { limit = 1001 }`,
				ExpectError: regexp.MustCompile(`(?s)limit.*between 1 and 1000`),
			},
		},
	})
}
