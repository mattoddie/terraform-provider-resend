package broadcast_test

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
	acctest.AddSweeper("resend_broadcast", sweepBroadcasts)
}

// sweepBroadcasts deletes the draft broadcasts left behind by failed
// acceptance tests, recognised by their name starting with prefix. Resend
// deletes drafts only, so broadcasts that were sent or scheduled stay.
func sweepBroadcasts(ctx context.Context, c *clients.Clients, prefix string) error {
	broadcasts, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Broadcast, bool, error) {
		resp, err := c.SDK.Broadcasts.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(b resend.Broadcast) string { return b.Id })
	if err != nil {
		return fmt.Errorf("listing broadcasts: %w", err)
	}
	for _, b := range broadcasts {
		if !strings.HasPrefix(b.Name, prefix) || b.Status != "draft" {
			continue
		}
		if _, err := c.SDK.Broadcasts.RemoveWithContext(ctx, b.Id); err != nil {
			return fmt.Errorf("deleting broadcast %s (%s): %w", b.Name, b.Id, err)
		}
	}
	return nil
}

// testConfig builds the configurations of one test: a segment to send to and
// the broadcast "test" in it.
type testConfig struct {
	segment string
	from    string
}

// newConfig returns the configuration builder of a test. It also removes
// the broadcasts the test leaves in the fake: the ones that were sent cannot
// be destroyed.
func newConfig(t *testing.T) testConfig {
	t.Helper()
	c := testConfig{segment: acctest.RandomName(t), from: "Test <hello@" + acctest.TestDomain(t) + ">"}
	t.Cleanup(func() {
		if acctest.UsingFake() {
			for _, b := range acctest.Fake().Collection(fakeresend.BroadcastsCollection).List() {
				acctest.Fake().Delete(fakeresend.BroadcastsCollection, b["id"].(string))
			}
		}
	})
	return c
}

// base is the segment "seg", and the broadcast "test" with the given extra
// body.
func (c testConfig) base(body string) string {
	return fmt.Sprintf(`
resource "resend_segment" "seg" {
  name = %q
}

resource "resend_broadcast" "test" {
  segment_id = resend_segment.seg.id
%s
}
`, c.segment, body)
}

// broadcast is a broadcast with the given name and subject, the test's sender
// and extra arguments.
func (c testConfig) broadcast(name, subject, extra string) string {
	return c.base(fmt.Sprintf(`  from    = %q
  name    = %q
  subject = %q
%s`, c.from, name, subject, extra))
}

// segmentOnly is the configuration without the broadcast, to destroy it.
func (c testConfig) segmentOnly() string {
	return fmt.Sprintf(`
resource "resend_segment" "seg" {
  name = %q
}
`, c.segment)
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

// fakeBroadcast returns the broadcast with the given name in the fake.
func fakeBroadcast(name string) (id string, b map[string]any, ok bool) {
	return acctest.Fake().Collection(fakeresend.BroadcastsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
}

// fakeBroadcastID returns the ID of the broadcast with the given name in the
// fake.
func fakeBroadcastID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := fakeBroadcast(name)
	if !ok {
		t.Fatalf("broadcast %s not found in the fake", name)
	}
	return id
}

// countBroadcasts returns how many broadcasts in the fake have the given name.
func countBroadcasts(name string) int {
	n := 0
	for _, b := range acctest.Fake().Collection(fakeresend.BroadcastsCollection).List() {
		if b["name"] == name {
			n++
		}
	}
	return n
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
