package account_test

import (
	"fmt"
	"regexp"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"
	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/hashicorp/terraform-plugin-testing/tfjsonpath"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

func TestAccEmailMetricsDataSource_basic(t *testing.T) {
	const totals, grouped = "data.resend_email_metrics.totals", "data.resend_email_metrics.grouped"
	checks := []statecheck.StateCheck{
		statecheck.ExpectKnownValue(totals, tfjsonpath.New("start_date"), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(totals, tfjsonpath.New("totals"), knownvalue.NotNull()),
		statecheck.ExpectKnownValue(totals, tfjsonpath.New("data"), knownvalue.ListExact(nil)),
		statecheck.ExpectKnownValue(grouped, tfjsonpath.New("metrics"), knownvalue.ListExact([]knownvalue.Check{str("sent"), str("delivery_rate")})),
		statecheck.ExpectKnownValue(grouped, tfjsonpath.New("totals"), knownvalue.MapSizeExact(2)),
		statecheck.ExpectKnownValue(grouped, tfjsonpath.New("granularity"), str("weekly")),
		// Configured dates stay as written even when the API echoes them as
		// timestamps.
		statecheck.ExpectKnownValue(grouped, tfjsonpath.New("start_date"), str("2026-11-01")),
		statecheck.ExpectKnownValue(grouped, tfjsonpath.New("end_date"), str("2026-12-04")),
	}
	if acctest.UsingFake() {
		checks = append(checks,
			statecheck.ExpectKnownValue(totals, tfjsonpath.New("metrics"), knownvalue.ListSizeExact(22)),
			statecheck.ExpectKnownValue(grouped, tfjsonpath.New("data"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"period": str("2026-11-30"), "domain_id": knownvalue.Null(), "domain_name": knownvalue.Null(),
					"email_id": knownvalue.Null(), "broadcast_id": knownvalue.Null(), "broadcast_name": knownvalue.Null(),
					"metrics": knownvalue.MapExact(map[string]knownvalue.Check{
						"sent": knownvalue.Float64Exact(0), "delivery_rate": knownvalue.Float64Exact(0),
					}),
				}),
			})),
			acctest.CheckFunc(func() error {
				for _, r := range acctest.Fake().Requests() {
					if r.Path == "/emails/metrics" && r.Query.Get("dimensions") == "period" {
						if got := r.Query.Encode(); got != "dimensions=period&end_date=2026-12-04&granularity=weekly&metrics=sent%2Cdelivery_rate&start_date=2026-11-01&timezone=Europe%2FLondon" {
							return fmt.Errorf("query = %s", got)
						}
						return nil
					}
				}
				return fmt.Errorf("no grouped metrics request")
			}),
		)
	}
	dataCase(t, resource.TestStep{
		Config: `
data "resend_email_metrics" "totals" {}

data "resend_email_metrics" "grouped" {
  start_date  = "2026-11-01"
  end_date    = "2026-12-04"
  timezone    = "Europe/London"
  granularity = "weekly"
  metrics     = ["sent", "delivery_rate"]
  dimensions  = ["period"]
}
`,
		ConfigStateChecks: checks,
	})
}

func TestAccEmailMetricsDataSource_invalid(t *testing.T) {
	dataCase(t,
		resource.TestStep{
			Config: `
data "resend_email_metrics" "test" {
  dimensions   = ["email"]
  broadcast_id = ["d91cd9bd-1176-453e-8fc1-35364d380206"]
}
`,
			ExpectError: regexp.MustCompile(`(?s)email dimension and email_id cannot be combined`),
		},
		resource.TestStep{
			Config:      `data "resend_email_metrics" "test" { metrics = ["sent", "nope"] }`,
			ExpectError: regexp.MustCompile(`(?s)value must be one of`),
		},
	)
}
