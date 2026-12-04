package topic_test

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
	acctest.AddSweeper("resend_topic", sweepTopics)
}

// sweepTopics deletes topics left behind by failed acceptance tests,
// recognised by their name starting with prefix.
func sweepTopics(ctx context.Context, c *clients.Clients, prefix string) error {
	topics, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]*resend.Topic, bool, error) {
		resp, err := c.SDK.Topics.ListWithContext(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(t *resend.Topic) string { return t.Id })
	if err != nil {
		return fmt.Errorf("listing topics: %w", err)
	}
	for _, t := range topics {
		if !strings.HasPrefix(t.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Topics.RemoveWithContext(ctx, t.Id); err != nil {
			return fmt.Errorf("deleting topic %s (%s): %w", t.Name, t.Id, err)
		}
	}
	return nil
}

// topicConfig is a resend_topic "test" with the given name and default
// subscription, plus extra arguments.
func topicConfig(name, subscription, extra string) string {
	return fmt.Sprintf(`
resource "resend_topic" "test" {
  name                 = %q
  default_subscription = %q
%s
}
`, name, subscription, extra)
}

// countTopics returns how many topics in the fake have the given name.
func countTopics(name string) int {
	n := 0
	for _, t := range acctest.Fake().Collection(fakeresend.TopicsCollection).List() {
		if t["name"] == name {
			n++
		}
	}
	return n
}

// fakeTopicID returns the ID of the topic with the given name in the fake.
func fakeTopicID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.TopicsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("topic %s not found in the fake", name)
	}
	return id
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
