package apikey_test

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) { acctest.Main(m) }

func init() {
	acctest.AddSweeper("resend_api_key", sweepAPIKeys)
}

// sweepAPIKeys deletes API keys left behind by failed acceptance tests. It
// only touches keys whose name starts with tfacc-, so never the key the
// sweeper itself uses.
func sweepAPIKeys(ctx context.Context, c *clients.Clients, prefix string) error {
	keys, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.ApiKey, bool, error) {
		resp, err := c.SDK.ApiKeys.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(k resend.ApiKey) string { return k.Id })
	if err != nil {
		return fmt.Errorf("listing API keys: %w", err)
	}
	for _, k := range keys {
		if !strings.HasPrefix(k.Name, prefix) {
			continue
		}
		if _, err := c.SDK.ApiKeys.RemoveWithContext(ctx, k.Id); err != nil {
			return fmt.Errorf("deleting API key %s (%s): %w", k.Name, k.Id, err)
		}
	}
	return nil
}

// keyConfig is a resend_api_key "test" with the given name and extra
// arguments, written as HCL.
func keyConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "resend_api_key" "test" {
  name = %q
%s
}
`, name, extra)
}

// requestCount counts the requests the fake recorded since its last
// ResetRequests with the given method and exact path.
func requestCount(method, path string) int {
	n := 0
	for _, r := range acctest.Fake().Requests() {
		if r.Method == method && r.Path == path {
			n++
		}
	}
	return n
}

// fakeKeyID returns the ID of the key with the given name in the fake.
func fakeKeyID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection("api-keys").Find(func(k map[string]any) bool { return k["name"] == name })
	if !ok {
		t.Fatalf("API key %s not found in the fake", name)
	}
	return id
}

var errTokenAfterImport = fmt.Errorf("token is set after import, want null")
