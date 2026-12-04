package event_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func init() {
	acctest.AddSweeper("resend_event", sweepEvents)
}

// sweepEvents deletes events left behind by failed acceptance tests,
// recognised by their name starting with prefix.
func sweepEvents(ctx context.Context, c *clients.Clients, prefix string) error {
	events, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.EventSummary, bool, error) {
		resp, err := c.SDK.Events.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(e resend.EventSummary) string { return e.Id })
	if err != nil {
		return fmt.Errorf("listing events: %w", err)
	}
	for _, e := range events {
		if !strings.HasPrefix(e.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Events.RemoveWithContext(ctx, e.Id); err != nil {
			return fmt.Errorf("deleting event %s (%s): %w", e.Name, e.Id, err)
		}
	}
	return nil
}

// eventConfig is a resend_event "test" with the given name, plus extra
// arguments.
func eventConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "resend_event" "test" {
  name = %q
%s
}
`, name, extra)
}

// fakeEventID returns the ID of the event with the given name in the fake.
func fakeEventID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.EventsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("event %s not found in the fake", name)
	}
	return id
}

// countEvents returns how many events in the fake have the given name.
func countEvents(name string) int {
	n := 0
	for _, e := range acctest.Fake().Collection(fakeresend.EventsCollection).List() {
		if e["name"] == name {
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

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
