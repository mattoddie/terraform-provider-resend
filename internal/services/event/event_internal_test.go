package event

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

// invokeSend invokes resend_event_send against fake for email with the
// given key ("" for none), returning the progress messages and the response.
func invokeSend(t *testing.T, c *clients.Clients, email, key string) ([]string, action.InvokeResponse) {
	t.Helper()
	ctx := context.Background()
	a := &sendAction{client: c}
	var sresp action.SchemaResponse
	a.Schema(ctx, action.SchemaRequest{}, &sresp)
	typ := sresp.Schema.Type().TerraformType(ctx).(tftypes.Object)
	keyVal := tftypes.NewValue(tftypes.String, nil)
	if key != "" {
		keyVal = tftypes.NewValue(tftypes.String, key)
	}
	raw := tftypes.NewValue(typ, map[string]tftypes.Value{
		"event":           tftypes.NewValue(tftypes.String, "user.created"),
		"contact_id":      tftypes.NewValue(tftypes.String, nil),
		"email":           tftypes.NewValue(tftypes.String, email),
		"payload":         tftypes.NewValue(tftypes.DynamicPseudoType, nil),
		"idempotency_key": keyVal,
	})
	var progress []string
	resp := action.InvokeResponse{SendProgress: func(e action.InvokeProgressEvent) { progress = append(progress, e.Message) }}
	a.Invoke(ctx, action.InvokeRequest{Config: tfsdk.Config{Schema: sresp.Schema, Raw: raw}}, &resp)
	return progress, resp
}

// TestSendAction_ReportsReplay checks that a send Resend replays (the
// Idempotent-Replayed header) is reported as not sent, with a warning, and
// that a send without a key is never replayed.
func TestSendAction_ReportsReplay(t *testing.T) {
	fake := fakeresend.New()
	t.Cleanup(fake.Close)
	c, err := clients.New(clients.Config{APIKey: fakeresend.APIKey, BaseURL: fake.URL(), RequestsPerSecond: 100, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	for i := range 2 {
		progress, resp := invokeSend(t, c, "a@example.com", "")
		if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 0 {
			t.Fatalf("send %d without a key: diags = %v, want none", i, resp.Diagnostics)
		}
		if len(progress) != 1 || !strings.HasPrefix(progress[0], "Sent event user.created for a@example.com") {
			t.Errorf("send %d without a key: progress = %q, want sent", i, progress)
		}
	}
	if _, resp := invokeSend(t, c, "b@example.com", "k1"); resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 0 {
		t.Fatalf("first send with a key: diags = %v, want none", resp.Diagnostics)
	}
	progress, resp := invokeSend(t, c, "b@example.com", "k1")
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 ||
		resp.Diagnostics.Warnings()[0].Summary() != "Event already sent" {
		t.Errorf("repeat with a key: diags = %v, want one already-sent warning", resp.Diagnostics)
	}
	if len(progress) != 1 || !strings.Contains(progress[0], "already accepted") || !strings.Contains(progress[0], "24 hours") {
		t.Errorf("repeat with a key: progress = %q, want a replay report", progress)
	}
	if n := len(fake.Collection(fakeresend.EventSendsCollection).List()); n != 3 {
		t.Errorf("events sent = %d, want 3 (two without a key, one with)", n)
	}
}

func TestIdempotencyKey_RandomByDefault(t *testing.T) {
	seen := map[string]bool{}
	for range 100 {
		k, err := idempotencyKey(types.StringNull())
		if err != nil {
			t.Fatal(err)
		}
		if len(k) != 36 || k[14] != '4' || !strings.ContainsRune("89ab", rune(k[19])) || seen[k] {
			t.Fatalf("key %q, want a new version 4 UUID", k)
		}
		seen[k] = true
	}
}
