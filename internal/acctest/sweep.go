package acctest

import (
	"context"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/hashicorp/terraform-plugin-testing/helper/resource"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
)

const (
	sweepBaseURL           = "https://api.resend.com/"
	sweepRequestsPerSecond = 2
	sweepMaxRetries        = 5
	sweepTimeout           = 10 * time.Minute
)

// SweepFunc deletes every object of one type whose name starts with prefix
// (NamePrefix), and nothing else.
type SweepFunc func(ctx context.Context, c *clients.Clients, prefix string) error

// AddSweeper registers a sweeper for objects left by failed acceptance tests.
// Call it from an init function in a _test.go file. Sweepers run only
// against the real API:
//
//	RESEND_ACC_REAL=1 RESEND_API_KEY=... go test ./internal/services/... -sweep=all
//
// (-sweep needs a value but it is ignored). dependencies names sweepers that
// must run first, such as for objects that block this one's deletion.
func AddSweeper(name string, f SweepFunc, dependencies ...string) {
	resource.AddTestSweepers(name, &resource.Sweeper{
		Name:         name,
		Dependencies: dependencies,
		F: func(string) error {
			if UsingFake() {
				return nil
			}
			c, err := sweepClients()
			if err != nil {
				return err
			}
			ctx, cancel := context.WithTimeout(context.Background(), sweepTimeout)
			defer cancel()
			return f(ctx, c, NamePrefix)
		},
	})
}

// Sweepable reports whether a sweeper may delete an object with this name.
func Sweepable(name string) bool { return strings.HasPrefix(name, NamePrefix) }

// sweepClients builds clients from RESEND_API_KEY, RESEND_BASE_URL and
// RESEND_REQUESTS_PER_SECOND as the provider does, with a lower default rate
// since sweepers make many unattended requests.
func sweepClients() (*clients.Clients, error) {
	base := os.Getenv("RESEND_BASE_URL")
	if base == "" {
		base = sweepBaseURL
	}
	rps := float64(sweepRequestsPerSecond)
	if v := os.Getenv("RESEND_REQUESTS_PER_SECOND"); v != "" {
		var err error
		rps, err = strconv.ParseFloat(v, 64)
		if err != nil || !(rps > 0) {
			return nil, fmt.Errorf("RESEND_REQUESTS_PER_SECOND must be a number greater than 0, got %q", v)
		}
	}
	c, err := clients.New(clients.Config{
		APIKey:            os.Getenv("RESEND_API_KEY"),
		BaseURL:           base,
		RequestsPerSecond: rps,
		MaxRetries:        sweepMaxRetries,
		UserAgent:         "terraform-provider-resend/sweeper (+https://registry.terraform.io/providers/mattoddie/resend)",
	})
	if err != nil {
		return nil, fmt.Errorf("sweeper clients (RESEND_API_KEY, RESEND_BASE_URL): %w", err)
	}
	return c, nil
}
