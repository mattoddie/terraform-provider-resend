package contact_test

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
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/services/contact"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

func TestMain(m *testing.M) {
	acctest.MainWithFakeSetup(m, func() {
		// The fake finishes an import within three polls; do not wait 5s
		// between them.
		contact.SetImportPollInterval(10 * time.Millisecond)
	})
}

func init() {
	acctest.AddSweeper("resend_contact", sweepContacts)
}

// sweepContacts deletes contacts left behind by failed acceptance tests,
// recognised by their email starting with prefix. Deleting a contact removes
// its segment memberships and topic subscriptions with it.
func sweepContacts(ctx context.Context, c *clients.Clients, prefix string) error {
	contacts, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Contact, bool, error) {
		resp, err := c.SDK.Contacts.ListWithContext(ctx, &resend.ListContactsOptions{Limit: opts.Limit, After: opts.After})
		return resp.Data, resp.HasMore, err
	}, func(c resend.Contact) string { return c.Id })
	if err != nil {
		return fmt.Errorf("listing contacts: %w", err)
	}
	for _, ct := range contacts {
		if !strings.HasPrefix(ct.Email, prefix) {
			continue
		}
		if _, err := c.SDK.Contacts.RemoveWithContext(ctx, &resend.RemoveContactOptions{Id: ct.Id}); err != nil {
			return fmt.Errorf("deleting contact %s (%s): %w", ct.Email, ct.Id, err)
		}
	}
	return nil
}

const (
	contactAddr = "resend_contact.test"
	// missingID is an ID no object has.
	missingID = "d91cd9bd-1176-453e-8fc1-35364d380206"
	// failBody is the response of a rejected request; 422 is not retried.
	failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
)

// testEmail returns a random address for a test contact; acctest.RandomName
// gives it the prefix the sweeper looks for.
func testEmail(t *testing.T) string { return acctest.RandomName(t) + "@example.com" }

// contactConfig is a resend_contact "test" with the given email, plus extra
// arguments.
func contactConfig(email, extra string) string {
	return fmt.Sprintf(`
resource "resend_contact" "test" {
  email = %q
%s
}
`, email, extra)
}

// propertiesConfig defines a string property "<prefix>_city" and a number
// property "<prefix>_age", referenced as resend_contact_property.city and
// resend_contact_property.age. Contact property keys are letters, digits and
// underscores.
func propertiesConfig(prefix string) string {
	return fmt.Sprintf(`
resource "resend_contact_property" "city" {
  key  = "%[1]s_city"
  type = "string"
}

resource "resend_contact_property" "age" {
  key  = "%[1]s_age"
  type = "number"
}
`, prefix)
}

// propertyPrefix returns a random prefix for contact property keys.
func propertyPrefix(t *testing.T) string {
	return strings.ReplaceAll(acctest.RandomName(t), "-", "_")
}

// segmentConfig is a resend_segment with the given resource name.
func segmentConfig(resourceName, name string) string {
	return fmt.Sprintf(`
resource "resend_segment" %q {
  name = %q
}
`, resourceName, name)
}

// topicConfig is a resend_topic with the given resource name and default
// subscription.
func topicConfig(resourceName, name, defaultSubscription string) string {
	return fmt.Sprintf(`
resource "resend_topic" %q {
  name                 = %q
  default_subscription = %q
}
`, resourceName, name, defaultSubscription)
}

// fakeContactID returns the ID of the contact with the given (lower-cased)
// email in the fake.
func fakeContactID(t *testing.T, email string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.ContactsCollection).Find(func(o map[string]any) bool {
		return o["email"] == strings.ToLower(email)
	})
	if !ok {
		t.Fatalf("contact %s not found in the fake", email)
	}
	return id
}

// countContacts returns how many contacts in the fake have the given email.
func countContacts(email string) int {
	n := 0
	for _, c := range acctest.Fake().Collection(fakeresend.ContactsCollection).List() {
		if c["email"] == strings.ToLower(email) {
			n++
		}
	}
	return n
}

// fakeIDByName returns the ID of the object with the given name in a fake
// collection.
func fakeIDByName(t *testing.T, collection, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(collection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("%s %s not found in the fake", collection, name)
	}
	return id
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

// resetRequests clears the fake's recorded requests; it does nothing against
// the real API. Use it as a step's PreConfig before counting requests.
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
