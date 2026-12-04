package suppression_test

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
	acctest.AddSweeper("resend_suppression", sweepSuppressions)
}

// sweepSuppressions deletes suppressions left behind by failed acceptance
// tests, recognised by their email starting with prefix.
func sweepSuppressions(ctx context.Context, c *clients.Clients, prefix string) error {
	found, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.SuppressionListEntry, bool, error) {
		resp, err := c.SDK.Suppressions.ListWithContext(ctx, &resend.ListSuppressionsOptions{Limit: opts.Limit, After: opts.After})
		return resp.Data, resp.HasMore, err
	}, func(s resend.SuppressionListEntry) string { return s.Id })
	if err != nil {
		return fmt.Errorf("listing suppressions: %w", err)
	}
	for _, s := range found {
		if !strings.HasPrefix(s.Email, prefix) {
			continue
		}
		if _, err := c.SDK.Suppressions.RemoveWithContext(ctx, s.Id); err != nil {
			return fmt.Errorf("deleting suppression %s (%s): %w", s.Email, s.Id, err)
		}
	}
	return nil
}

// testEmail returns a random address for a test suppression;
// acctest.RandomName gives it the prefix the sweeper looks for.
func testEmail(t *testing.T) string { return strings.ToLower(acctest.RandomName(t)) + "@example.com" }

// suppressionConfig is a resend_suppression "test" with the given email.
func suppressionConfig(email string) string {
	return fmt.Sprintf(`
resource "resend_suppression" "test" {
  email = %q
}
`, email)
}

// countSuppressions returns how many suppressions in the fake have the email.
func countSuppressions(email string) int {
	n := 0
	for _, s := range acctest.Fake().Collection(fakeresend.SuppressionsCollection).List() {
		if s["email"] == email {
			n++
		}
	}
	return n
}

// fakeSuppressionID returns the ID of the suppression with the given email in
// the fake.
func fakeSuppressionID(t *testing.T, email string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.SuppressionsCollection).Find(func(o map[string]any) bool { return o["email"] == email })
	if !ok {
		t.Fatalf("suppression %s not found in the fake", email)
	}
	return id
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
