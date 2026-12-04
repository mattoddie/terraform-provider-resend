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
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func seedLog(endpoint, method string, status int, extra map[string]any) string {
	l := map[string]any{
		"created_at": "2026-12-04 10:00:00.000000+00", "endpoint": endpoint, "method": method,
		"response_status": status, "user_agent": "resend-go/4.15.0",
	}
	for k, v := range extra {
		l[k] = v
	}
	return acctest.Fake().Seed(fakeresend.LogsCollection, l)
}

func TestAccLogDataSources_basic(t *testing.T) {
	acctest.SkipIfReal(t, "reads logs seeded in the fake")
	// Start from an empty log, whatever other tests seeded.
	for _, l := range acctest.Fake().Collection(fakeresend.LogsCollection).List() {
		acctest.Fake().Delete(fakeresend.LogsCollection, l["id"].(string))
	}
	seedLog("/domains", "GET", 200, nil)
	second := seedLog("/emails", "POST", 200, map[string]any{
		"request_body":  map[string]any{"from": "hello@example.com", "to": []any{"a@example.com"}},
		"response_body": map[string]any{"id": "e1"},
	})
	newest := seedLog("/api-keys", "GET", 401, map[string]any{"user_agent": nil})
	const one, list = "data.resend_log.second", "data.resend_logs.two"
	dataCase(t, resource.TestStep{
		Config: fmt.Sprintf(`
data "resend_log" "second" { id = %q }
data "resend_logs" "two" { limit = 2 }
data "resend_logs" "default" {}
`, second),
		ConfigStateChecks: []statecheck.StateCheck{
			statecheck.ExpectKnownValue(one, tfjsonpath.New("endpoint"), str("/emails")),
			statecheck.ExpectKnownValue(one, tfjsonpath.New("method"), str("POST")),
			statecheck.ExpectKnownValue(one, tfjsonpath.New("response_status"), num(200)),
			statecheck.ExpectKnownValue(one, tfjsonpath.New("user_agent"), str("resend-go/4.15.0")),
			statecheck.ExpectKnownValue(one, tfjsonpath.New("request_body"), str(`{"from":"hello@example.com","to":["a@example.com"]}`)),
			statecheck.ExpectKnownValue(one, tfjsonpath.New("response_body"), str(`{"id":"e1"}`)),
			statecheck.ExpectKnownValue(list, tfjsonpath.New("logs"), knownvalue.ListExact([]knownvalue.Check{
				knownvalue.ObjectExact(map[string]knownvalue.Check{
					"id": str(newest), "created_at": str("2026-12-04 10:00:00.000000+00"), "endpoint": str("/api-keys"),
					"method": str("GET"), "response_status": num(401), "user_agent": knownvalue.Null(),
				}),
				knownvalue.ObjectPartial(map[string]knownvalue.Check{"id": str(second)}),
			})),
			statecheck.ExpectKnownValue("data.resend_logs.default", tfjsonpath.New("logs"), knownvalue.ListSizeExact(3)),
		},
	})
}

func TestAccLogDataSource_notFound(t *testing.T) {
	dataCase(t, resource.TestStep{
		Config:      `data "resend_log" "test" { id = "d91cd9bd-1176-453e-8fc1-35364d380206" }`,
		ExpectError: regexp.MustCompile(`No Resend log entry has the ID`),
	})
}
