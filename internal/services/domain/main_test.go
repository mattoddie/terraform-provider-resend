package domain_test

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/statecheck"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/services/domain"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) {
	acctest.MainWithFakeSetup(m, func() {
		// Against the fake, which verifies a domain on the second poll, poll
		// every 5s rather than every 10s, and ask for verification again
		// every 10s rather than every minute.
		domain.SetPollInterval(5 * time.Second)
		domain.SetReverifyInterval(10 * time.Second)
	})
}

func init() {
	acctest.AddSweeper("resend_domain", sweepDomains)
}

// sweepDomains deletes domains left behind by failed acceptance tests. It
// never touches RESEND_TEST_DOMAIN, whose name does not start with tfacc-.
func sweepDomains(ctx context.Context, c *clients.Clients, prefix string) error {
	domains, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Domain, bool, error) {
		resp, err := c.SDK.Domains.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(d resend.Domain) string { return d.Id })
	if err != nil {
		return fmt.Errorf("listing domains: %w", err)
	}
	for _, d := range domains {
		if !strings.HasPrefix(d.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Domains.RemoveWithContext(ctx, d.Id); err != nil {
			return fmt.Errorf("deleting domain %s (%s): %w", d.Name, d.Id, err)
		}
	}
	return nil
}

// domainConfig is a resend_domain "test" with the given name and extra
// arguments, written as HCL.
func domainConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "resend_domain" "test" {
  name = %q
%s
}
`, name, extra)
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

// expectRequestsAtLeast is expectRequests for at least want requests, for
// counts that depend on timers: a slow machine can send one more.
func expectRequestsAtLeast(method, pathPattern string, want int) statecheck.StateCheck {
	return acctest.CheckFunc(func() error {
		if !acctest.UsingFake() {
			return nil
		}
		if got := requestCount(method, pathPattern); got < want {
			return fmt.Errorf("%s %s: %d requests, want at least %d", method, pathPattern, got, want)
		}
		return nil
	})
}
