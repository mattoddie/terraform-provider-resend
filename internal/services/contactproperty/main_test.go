package contactproperty_test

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
	acctest.AddSweeper("resend_contact_property", sweepContactProperties)
}

// keyPrefix is what test keys start with: keys allow only letters, digits and
// underscores, so the sweeper's prefix (which has a hyphen) cannot be used.
var keyPrefix = strings.ReplaceAll(acctest.NamePrefix, "-", "_")

// sweepContactProperties deletes contact properties left behind by failed
// acceptance tests, recognised by their key starting with the prefix.
func sweepContactProperties(ctx context.Context, c *clients.Clients, _ string) error {
	props, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.ContactProperty, bool, error) {
		resp, err := c.SDK.ContactProperties.ListWithOptions(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(p resend.ContactProperty) string { return p.Id })
	if err != nil {
		return fmt.Errorf("listing contact properties: %w", err)
	}
	for _, p := range props {
		if !strings.HasPrefix(p.Key, keyPrefix) {
			continue
		}
		if _, err := c.SDK.ContactProperties.RemoveWithContext(ctx, p.Id); err != nil {
			return fmt.Errorf("deleting contact property %s (%s): %w", p.Key, p.Id, err)
		}
	}
	return nil
}

// randomKey returns a key for a test property: letters, digits and
// underscores only.
func randomKey(t *testing.T) string {
	t.Helper()
	return strings.ReplaceAll(acctest.RandomName(t), "-", "_")
}

// propertyConfig is a resend_contact_property "test" with the given key and
// type, plus extra arguments.
func propertyConfig(key, typ, extra string) string {
	return fmt.Sprintf(`
resource "resend_contact_property" "test" {
  key  = %q
  type = %q
%s
}
`, key, typ, extra)
}

// countProperties returns how many contact properties in the fake have the
// given key.
func countProperties(key string) int {
	n := 0
	for _, p := range acctest.Fake().Collection(fakeresend.ContactPropertiesCollection).List() {
		if p["key"] == key {
			n++
		}
	}
	return n
}

// fakePropertyID returns the ID of the contact property with the given key in
// the fake.
func fakePropertyID(t *testing.T, key string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.ContactPropertiesCollection).Find(func(o map[string]any) bool { return o["key"] == key })
	if !ok {
		t.Fatalf("contact property %s not found in the fake", key)
	}
	return id
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
