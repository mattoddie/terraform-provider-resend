package inbox_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-testing/knownvalue"
	"github.com/hashicorp/terraform-plugin-testing/plancheck"
	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func init() {
	acctest.AddSweeper("resend_inbox", sweepInboxes)
}

// sweepInboxes deletes inboxes left behind by failed acceptance tests,
// recognised by their address starting with prefix. Deleting an inbox removes
// its labels with it.
func sweepInboxes(ctx context.Context, c *clients.Clients, prefix string) error {
	found, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.InboxListItem, bool, error) {
		resp, err := c.SDK.Inboxes.ListWithContext(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(i resend.InboxListItem) string { return i.Id })
	if err != nil {
		return fmt.Errorf("listing inboxes: %w", err)
	}
	for _, i := range found {
		if !strings.HasPrefix(i.EmailAddress, prefix) {
			continue
		}
		if _, err := c.SDK.Inboxes.RemoveWithContext(ctx, i.Id); err != nil {
			return fmt.Errorf("deleting inbox %s (%s): %w", i.EmailAddress, i.Id, err)
		}
	}
	return nil
}

const (
	inboxAddr = "resend_inbox.test"
	// missingID is an ID no object has.
	missingID = "d91cd9bd-1176-453e-8fc1-35364d380206"
	// failBody is the response of a rejected request; 422 is not retried.
	failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
)

var (
	emptyPlan     = []plancheck.PlanCheck{plancheck.ExpectEmptyPlan()}
	replaceAction = func(addr string) []plancheck.PlanCheck {
		return []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionDestroyBeforeCreate)}
	}
	updateAction = func(addr string) []plancheck.PlanCheck {
		return []plancheck.PlanCheck{plancheck.ExpectResourceAction(addr, plancheck.ResourceActionUpdate)}
	}
)

func str(s string) knownvalue.Check { return knownvalue.StringExact(s) }

// testDomain returns the domain a test's inboxes are on. Against the fake it
// is a new domain that the fake is made to have; against the real API it is
// RESEND_TEST_DOMAIN.
func testDomain(t *testing.T) string {
	t.Helper()
	name := acctest.TestDomain(t)
	if acctest.UsingFake() {
		id := acctest.Fake().Collection(fakeresend.DomainsCollection).Create(map[string]any{"name": name})
		t.Cleanup(func() { acctest.Fake().Delete(fakeresend.DomainsCollection, id) })
	}
	return name
}

// testAddress returns a random lower-case inbox address on domain;
// acctest.RandomName gives it the prefix the sweeper looks for.
func testAddress(t *testing.T, domain string) string {
	return acctest.RandomName(t) + "@" + domain
}

// inboxConfig is a resend_inbox "test" with the given address, plus extra
// arguments.
func inboxConfig(address, extra string) string {
	return fmt.Sprintf(`
resource "resend_inbox" "test" {
  email_address = %q
%s
}
`, address, extra)
}

// fakeInboxID returns the ID of the inbox with the given address in the fake.
func fakeInboxID(t *testing.T, address string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.InboxesCollection).Find(func(o map[string]any) bool {
		return o["email_address"] == strings.ToLower(address)
	})
	if !ok {
		t.Fatalf("inbox %s not found in the fake", address)
	}
	return id
}

// countInboxes returns how many inboxes in the fake have the address.
func countInboxes(address string) int {
	n := 0
	for _, in := range acctest.Fake().Collection(fakeresend.InboxesCollection).List() {
		if in["email_address"] == strings.ToLower(address) {
			n++
		}
	}
	return n
}

func resetRequests() {
	if acctest.UsingFake() {
		acctest.Fake().ResetRequests()
	}
}

// expectRequests is a state check that the fake recorded want requests with
// the given method and a path matching pathPattern since the last
// resetRequests. It passes against the real API.
func expectRequests(method, pathPattern string, want int) statecheck.StateCheck {
	re := regexp.MustCompile("^" + pathPattern + "$")
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		got := 0
		for _, r := range acctest.Fake().Requests() {
			if r.Method == method && re.MatchString(r.Path) {
				got++
			}
		}
		if got != want {
			return fmt.Errorf("%s %s: %d requests, want %d", method, pathPattern, got, want)
		}
		return nil
	})
}

// lastRequestBody returns the body of the last request with the method and a
// path matching pathPattern.
func lastRequestBody(method, pathPattern string) (string, bool) {
	re := regexp.MustCompile("^" + pathPattern + "$")
	reqs := acctest.Fake().Requests()
	for i := len(reqs) - 1; i >= 0; i-- {
		if reqs[i].Method == method && re.MatchString(reqs[i].Path) {
			return string(reqs[i].Body), true
		}
	}
	return "", false
}
