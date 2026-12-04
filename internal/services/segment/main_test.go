package segment_test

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
	acctest.AddSweeper("resend_segment", sweepSegments)
}

// sweepSegments deletes segments left behind by failed acceptance tests,
// recognised by their name starting with prefix.
func sweepSegments(ctx context.Context, c *clients.Clients, prefix string) error {
	segments, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Segment, bool, error) {
		resp, err := c.SDK.Segments.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(s resend.Segment) string { return s.Id })
	if err != nil {
		return fmt.Errorf("listing segments: %w", err)
	}
	for _, s := range segments {
		if !strings.HasPrefix(s.Name, prefix) {
			continue
		}
		if _, err := c.SDK.Segments.RemoveWithContext(ctx, s.Id); err != nil {
			return fmt.Errorf("deleting segment %s (%s): %w", s.Name, s.Id, err)
		}
	}
	return nil
}

// segmentConfig is a resend_segment "test" with the given name, plus extra
// arguments.
func segmentConfig(name, extra string) string {
	return fmt.Sprintf(`
resource "resend_segment" "test" {
  name = %q
%s
}
`, name, extra)
}

// countSegments returns how many segments in the fake have the given name.
func countSegments(name string) int {
	n := 0
	for _, s := range acctest.Fake().Collection(fakeresend.SegmentsCollection).List() {
		if s["name"] == name {
			n++
		}
	}
	return n
}

// fakeSegmentID returns the ID of the segment with the given name in the fake.
func fakeSegmentID(t *testing.T, name string) string {
	t.Helper()
	id, _, ok := acctest.Fake().Collection(fakeresend.SegmentsCollection).Find(func(o map[string]any) bool { return o["name"] == name })
	if !ok {
		t.Fatalf("segment %s not found in the fake", name)
	}
	return id
}

// failBody is the response of a rejected request; 422 is not retried.
const failBody = `{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`
