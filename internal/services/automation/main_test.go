package automation_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func init() {
	acctest.AddSweeper("resend_automation", sweepAutomations)
}

// sweepAutomations deletes automations left behind by failed acceptance
// tests, recognised by their name starting with prefix (copies made by
// resend_automation_duplicate included).
func sweepAutomations(ctx context.Context, c *clients.Clients, prefix string) error {
	automations, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.AutomationListItem, bool, error) {
		resp, err := c.SDK.Automations.ListWithOptions(ctx, &resend.ListAutomationsOptions{Limit: opts.Limit, After: opts.After})
		return resp.Data, resp.HasMore, err
	}, func(a resend.AutomationListItem) string { return a.Id })
	if err != nil {
		return fmt.Errorf("listing automations: %w", err)
	}
	for _, a := range automations {
		if !strings.HasPrefix(a.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Automations.RemoveWithContext(ctx, a.Id); err != nil {
			return fmt.Errorf("deleting automation %s (%s): %w", a.Name, a.Id, err)
		}
	}
	return nil
}

// testConfig builds the configurations of one test: the trigger event and the
// automation "test".
type testConfig struct {
	event string
}

func newConfig(t *testing.T) testConfig {
	t.Helper()
	return testConfig{event: acctest.RandomName(t)}
}

// Steps and connections as HCL expressions; the trigger names the test's
// event.
const (
	twoSteps = `jsonencode([
    { key = "start", type = "trigger", config = { event_name = resend_event.trigger.name } },
    { key = "wait", type = "delay", config = { duration = "1 hour" } },
  ])`
	threeSteps = `jsonencode([
    { key = "start", type = "trigger", config = { event_name = resend_event.trigger.name } },
    { key = "wait", type = "delay", config = { duration = "2 hours" } },
    { key = "verified", type = "wait_for_event", config = { event_name = resend_event.trigger.name, timeout = "1 day" } },
  ])`
	oneConnection    = `jsonencode([{ from = "start", to = "wait" }])`
	threeConnections = `jsonencode([
    { from = "start", to = "wait" },
    { from = "wait", to = "verified" },
  ])`
)

// automation is the trigger event and an automation with the given name,
// steps, connections and extra arguments.
func (c testConfig) automation(name, steps, connections, extra string) string {
	return fmt.Sprintf(`
resource "resend_event" "trigger" {
  name = %q
}

resource "resend_automation" "test" {
  name        = %q
  steps       = %s
  connections = %s
%s
}
`, c.event, name, steps, connections, extra)
}

// basic is the two-step automation with the given name.
func (c testConfig) basic(name string) string {
	return c.automation(name, twoSteps, oneConnection, "")
}

// fakeAutomation returns the automation with the given name in the fake.
func fakeAutomation(name string) (id string, a map[string]any, ok bool) {
	return acctest.Fake().Collection(fakeresend.AutomationsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
}

// fakeAutomationID returns the ID of the automation with the given name in
// the fake.
func fakeAutomationID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := fakeAutomation(name)
	if !ok {
		t.Fatalf("automation %s not found in the fake", name)
	}
	return id
}

// countAutomations returns how many automations in the fake have the given
// name.
func countAutomations(name string) int {
	n := 0
	for _, a := range acctest.Fake().Collection(fakeresend.AutomationsCollection).List() {
		if a["name"] == name {
			n++
		}
	}
	return n
}

// trigger is a terraform_data resource that invokes the given action after it
// is created.
func trigger(resourceName, action string) string {
	return fmt.Sprintf(`
resource "terraform_data" %q {
  input = %q

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, resourceName, resourceName, action)
}

// resetRequests clears the fake's recorded requests; it does nothing against
// the real API.
func resetRequests() {
	if acctest.UsingFake() {
		acctest.Fake().ResetRequests()
	}
}

// requestBodies returns the bodies of the requests the fake recorded, since
// its last ResetRequests, with the given method and a path matching
// pathPattern.
func requestBodies(method, pathPattern string) []string {
	re := regexp.MustCompile("^" + pathPattern + "$")
	var out []string
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && re.MatchString(r.Path) {
			out = append(out, strings.TrimSpace(string(r.Body)))
		}
	}
	return out
}

// expectRequests is a state check that the fake recorded want requests with
// the given method and path pattern. It passes against the real API.
func expectRequests(method, pathPattern string, want int) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		if got := len(requestBodies(method, pathPattern)); got != want {
			return fmt.Errorf("%s %s: %d requests, want %d", method, pathPattern, got, want)
		}
		return nil
	})
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
