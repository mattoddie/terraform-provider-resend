package account_test

import (
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func TestAccUsageDataSource_basic(t *testing.T) {
	const ds = "data.resend_usage.this"
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("emails").AtMapKey("monthly").AtMapKey("used"), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(ds, tfjsonpath.New("rate_limit").AtMapKey("limit"), knownvalue.NotNull()),
	}
	if acctest.UsingFake() {
		acctest.Fake().Seed(fakeresend.UsageCollection, map[string]any{
			"id": "usage",
			"emails": map[string]any{
				"daily":   map[string]any{"used": 12, "limit": 100, "sent": 10, "received": 2, "resets_at": "2026-12-05T00:00:00Z"},
				"monthly": map[string]any{"used": 1200, "limit": 3000, "sent": 1100, "received": 100, "resets_at": "2027-01-01T00:00:00Z"},
			},
			"contacts":        map[string]any{"used": 5, "limit": 1000},
			"segments":        map[string]any{"used": 1, "limit": nil},
			"broadcasts":      map[string]any{"used": 0, "limit": nil},
			"ai_credits":      map[string]any{"used": 3, "limit": 50, "next_increase_at": nil},
			"automation_runs": map[string]any{"used": 7, "limit": 1000, "resets_at": "2027-01-01T00:00:00Z"},
			"domains":         map[string]any{"used": 2, "limit": 1},
			"rate_limit":      map[string]any{"limit": 2, "duration": "1s"},
		})
		checks = append(checks,
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("emails").AtMapKey("daily"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"used": num(12), "limit": num(100), "sent": num(10), "received": num(2), "resets_at": str("2026-12-05T00:00:00Z"),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("emails").AtMapKey("monthly").AtMapKey("limit"), num(3000)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("contacts"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"used": num(5), "limit": num(1000),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("segments").AtMapKey("limit"), knownvalue.Null()),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("ai_credits"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"used": num(3), "limit": num(50), "next_increase_at": knownvalue.Null(),
			})),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("automation_runs").AtMapKey("resets_at"), str("2027-01-01T00:00:00Z")),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("domains").AtMapKey("used"), num(2)),
			statecheck.ExpectKnownValue(ds, tfjsonpath.New("rate_limit"), knownvalue.ObjectExact(map[string]knownvalue.Check{
				"limit": num(2), "duration": str("1s"),
			})),
		)
	}
	dataCase(t, resource.TestStep{
		Config:            `data "resend_usage" "this" {}`,
		ConfigStateChecks: checks,
	})
}
