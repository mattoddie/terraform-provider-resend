package webhook_test

import (
	"context"
	"fmt"
	"net/url"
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
	acctest.AddSweeper("resend_webhook", sweepWebhooks)
}

// sweepWebhooks deletes webhooks left behind by failed acceptance tests.
// Webhooks have no name, so tests give them an endpoint on a host that starts
// with tfacc- (see endpointFor) and the sweeper deletes those.
func sweepWebhooks(ctx context.Context, c *clients.Clients, prefix string) error {
	hooks, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.WebhookInList, bool, error) {
		resp, err := c.SDK.Webhooks.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(h resend.WebhookInList) string { return h.Id })
	if err != nil {
		return fmt.Errorf("listing webhooks: %w", err)
	}
	for _, h := range hooks {
		u, err := url.Parse(h.Endpoint)
		if err != nil || !strings.HasPrefix(u.Hostname(), prefix) {
			continue
		}
		if _, err := c.SDK.Webhooks.RemoveWithContext(ctx, h.Id); err != nil {
			return fmt.Errorf("deleting webhook %s (%s): %w", h.Endpoint, h.Id, err)
		}
	}
	return nil
}

// endpointFor returns a unique https endpoint for a test webhook, on a host
// the sweeper recognises.
func endpointFor(t *testing.T, path string) string {
	t.Helper()
	return "https://" + acctest.RandomName(t) + ".example.com" + path
}

// webhookConfig is a resend_webhook "test" with the given endpoint, events
// (written as an HCL list) and extra arguments.
func webhookConfig(endpoint, events, extra string) string {
	return fmt.Sprintf(`
resource "resend_webhook" "test" {
  endpoint = %q
  events   = %s
%s
}
`, endpoint, events, extra)
}

// triggerConfig is a terraform_data "trigger" that invokes the given action
// after it is created.
func triggerConfig(action string) string {
	return fmt.Sprintf(`
resource "terraform_data" "trigger" {
  input = "trigger"

  lifecycle {
    action_trigger {
      events  = [after_create]
      actions = [%s]
    }
  }
}
`, action)
}

// requestCount counts the requests the fake recorded, since its last
// ResetRequests, with the given method and a path matching pathPattern.
func requestCount(method, pathPattern string) int {
	re := regexp.MustCompile("^" + pathPattern + "$")
	n := 0
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && re.MatchString(r.Path) {
			n++
		}
	}
	return n
}

// resetRequests clears the fake's recorded requests; it does nothing against
// the real API. Use it as a step's PreConfig before counting requests.
func resetRequests() {
	if acctest.UsingFake() {
		acctest.Fake().ResetRequests()
	}
}

// expectRequests is a state check that the fake recorded want requests with
// the given method and path pattern (see requestCount). It passes against
// the real API.
func expectRequests(method, pathPattern string, want int) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		if got := requestCount(method, pathPattern); got != want {
			return fmt.Errorf("%s %s: %d requests, want %d", method, pathPattern, got, want)
		}
		return nil
	})
}

// fakeWebhookID returns the ID of the webhook with the given endpoint in the
// fake.
func fakeWebhookID(t *testing.T, endpoint string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.WebhooksCollection).Find(func(h map[string]any) bool { return h["endpoint"] == endpoint })
	if !ok {
		t.Fatalf("webhook %s not found in the fake", endpoint)
	}
	return id
}
