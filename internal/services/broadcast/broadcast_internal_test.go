package broadcast

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

func str(s string) *string { return &s }

func TestSetFromAPI_Nulls(t *testing.T) {
	var m broadcastModel
	m.setFromAPI(resendx.Broadcast{ID: "b", SegmentID: "s", From: "f", Subject: "S", Status: "draft", CreatedAt: "c", HTML: str("")})
	if !m.Name.IsNull() || !m.ReplyTo.IsNull() || !m.PreviewText.IsNull() || !m.HTML.IsNull() || !m.Text.IsNull() || !m.TopicID.IsNull() {
		t.Errorf("unset optional values = %+v, want null", m)
	}
	m.setFromAPI(resendx.Broadcast{ID: "b", Name: str("N"), ReplyTo: []string{"a@example.com"}, TopicID: str("t"), Text: str("x")})
	if m.Name.ValueString() != "N" || len(m.ReplyTo.Elements()) != 1 || m.TopicID.ValueString() != "t" || m.Text.ValueString() != "x" {
		t.Errorf("values = %+v", m)
	}
}

func TestContentChanged(t *testing.T) {
	base := func() broadcastModel {
		return broadcastModel{
			SegmentID: types.StringValue("s"), From: types.StringValue("f"), Subject: types.StringValue("S"),
			Name: types.StringNull(), ReplyTo: types.ListNull(types.StringType), PreviewText: types.StringNull(),
			HTML: types.StringValue("<p>x</p>"), Text: types.StringValue("x"), TopicID: types.StringNull(),
		}
	}
	emptyList := types.ListValueMust(types.StringType, nil)
	for _, tc := range []struct {
		name     string
		change   func(m *broadcastModel)
		withText bool
		want     bool
	}{
		{"same", func(*broadcastModel) {}, true, false},
		{"subject", func(m *broadcastModel) { m.Subject = types.StringValue("T") }, true, true},
		{"topic cleared", func(m *broadcastModel) { m.TopicID = types.StringValue("t") }, true, true},
		{"reply_to [] equals null", func(m *broadcastModel) { m.ReplyTo = emptyList }, true, false},
		{"reply_to added", func(m *broadcastModel) {
			m.ReplyTo = types.ListValueMust(types.StringType, []attr.Value{types.StringValue("a@example.com")})
		}, true, true},
		{"text differs, compared", func(m *broadcastModel) { m.Text = types.StringValue("y") }, true, true},
		{"text differs, left to Resend", func(m *broadcastModel) { m.Text = types.StringValue("y") }, false, false},
		{"unknown segment_id", func(m *broadcastModel) { m.SegmentID = types.StringUnknown() }, true, false},
		{"unknown html with another change", func(m *broadcastModel) {
			m.HTML = types.StringUnknown()
			m.Subject = types.StringValue("T")
		}, true, false},
		{"unknown reply_to element", func(m *broadcastModel) {
			m.ReplyTo = types.ListValueMust(types.StringType, []attr.Value{types.StringUnknown()})
		}, true, false},
		{"unknown text, left to Resend", func(m *broadcastModel) { m.Text = types.StringUnknown(); m.Subject = types.StringValue("T") }, false, true},
	} {
		plan := base()
		tc.change(&plan)
		if got := plan.contentChanged(base(), tc.withText); got != tc.want {
			t.Errorf("%s: contentChanged = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// TestModifyPlan checks the error for a change to a broadcast that is not a
// draft, and that nothing is reported for an unchanged or not yet known one.
func TestModifyPlan(t *testing.T) {
	ctx := context.Background()
	r := &broadcastResource{}
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(ctx)
	raw := func(m broadcastModel) tftypes.Value {
		st := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}
		if diags := st.Set(ctx, &m); diags.HasError() {
			t.Fatal(diags)
		}
		return st.Raw
	}
	model := func(status string) broadcastModel {
		return broadcastModel{
			ID: types.StringValue("b1"), SegmentID: types.StringValue("s"), From: types.StringValue("f"), Subject: types.StringValue("S"),
			Name: types.StringNull(), ReplyTo: types.ListNull(types.StringType), PreviewText: types.StringNull(),
			HTML: types.StringValue("<p>x</p>"), Text: types.StringNull(), TopicID: types.StringNull(),
			Status: types.StringValue(status), CreatedAt: types.StringValue("c"),
		}
	}
	for _, tc := range []struct {
		name    string
		status  string
		change  func(m *broadcastModel)
		wantErr bool
	}{
		{"unchanged, sent", "sent", func(*broadcastModel) {}, false},
		{"changed, sent", "sent", func(m *broadcastModel) { m.Subject = types.StringValue("T") }, true},
		{"changed, queued", "queued", func(m *broadcastModel) { m.Subject = types.StringValue("T") }, true},
		{"changed, draft", "draft", func(m *broadcastModel) { m.Subject = types.StringValue("T") }, false},
		{"unknown segment, sent", "sent", func(m *broadcastModel) { m.SegmentID = types.StringUnknown() }, false},
		{"unknown topic, sent", "sent", func(m *broadcastModel) { m.TopicID = types.StringUnknown() }, false},
		{"unknown html, sent", "sent", func(m *broadcastModel) { m.HTML = types.StringUnknown() }, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			state, plan := model(tc.status), model(tc.status)
			tc.change(&plan)
			// The configuration leaves text to Resend: it is null in config.
			req := resource.ModifyPlanRequest{
				State:  tfsdk.State{Schema: sch.Schema, Raw: raw(state)},
				Plan:   tfsdk.Plan{Schema: sch.Schema, Raw: raw(plan)},
				Config: tfsdk.Config{Schema: sch.Schema, Raw: raw(plan)},
			}
			resp := resource.ModifyPlanResponse{Plan: req.Plan}
			r.ModifyPlan(ctx, req, &resp)
			if got := resp.Diagnostics.HasError(); got != tc.wantErr {
				t.Fatalf("diagnostics = %v, want error: %v", resp.Diagnostics, tc.wantErr)
			}
			if tc.wantErr {
				d := resp.Diagnostics.Errors()[0].Detail()
				if !strings.Contains(d, "Broadcast b1 has status "+tc.status+"; only drafts can be changed. Remove it from configuration or use resend_broadcast_duplicate.") {
					t.Errorf("detail = %q", d)
				}
			}
		})
	}
}

func TestDisplayName(t *testing.T) {
	for _, tc := range []struct {
		b    resendx.Broadcast
		want string
	}{
		{resendx.Broadcast{ID: "i", Name: str("N"), Subject: "S"}, "N"},
		{resendx.Broadcast{ID: "i", Name: str(""), Subject: "S"}, "S"},
		{resendx.Broadcast{ID: "i"}, "i"},
	} {
		if got := displayName(tc.b); got != tc.want {
			t.Errorf("displayName(%+v) = %q, want %q", tc.b, got, tc.want)
		}
	}
}

// deleteBroadcast runs the resource's Delete for the broadcast with id.
func deleteBroadcast(t *testing.T, c *clients.Clients, id string) resource.DeleteResponse {
	t.Helper()
	ctx := context.Background()
	r := &broadcastResource{client: c}
	var sch resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &sch)
	typ := sch.Schema.Type().TerraformType(ctx)
	state := tfsdk.State{Schema: sch.Schema, Raw: tftypes.NewValue(typ, nil)}
	model := broadcastModel{ID: types.StringValue(id), ReplyTo: types.ListNull(types.StringType)}
	if diags := state.Set(ctx, &model); diags.HasError() {
		t.Fatal(diags)
	}
	resp := resource.DeleteResponse{State: state}
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
	return resp
}

// TestBroadcastDelete checks what destroying a broadcast does in each status:
// a draft is deleted, one that was sent or scheduled is left in Resend with a
// warning (acceptance tests cannot see warnings), and other failures stay
// errors.
func TestBroadcastDelete(t *testing.T) {
	s := fakeresend.New()
	t.Cleanup(s.Close)
	c, err := clients.New(clients.Config{APIKey: fakeresend.APIKey, BaseURL: s.URL(), RequestsPerSecond: 1000, MaxRetries: 1, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	var seg struct{ ID string }
	if err := c.X.Do(ctx, http.MethodPost, "segments", map[string]any{"name": "S"}, &seg); err != nil {
		t.Fatal(err)
	}
	create := func() string {
		var out struct{ ID string }
		if err := c.X.Do(ctx, http.MethodPost, "broadcasts", map[string]any{"segment_id": seg.ID, "from": "a@example.com", "subject": "S"}, &out); err != nil {
			t.Fatal(err)
		}
		return out.ID
	}

	t.Run("draft", func(t *testing.T) {
		id := create()
		resp := deleteBroadcast(t, c, id)
		if len(resp.Diagnostics) != 0 {
			t.Errorf("diagnostics = %v, want none", resp.Diagnostics)
		}
		if _, err := c.X.GetBroadcast(ctx, id); !resendx.IsNotFound(err) {
			t.Errorf("the draft is still there: %v", err)
		}
	})
	t.Run("already gone", func(t *testing.T) {
		if resp := deleteBroadcast(t, c, "gone"); len(resp.Diagnostics) != 0 {
			t.Errorf("diagnostics = %v, want none", resp.Diagnostics)
		}
	})
	t.Run("sent", func(t *testing.T) {
		id := create()
		if err := c.X.SendBroadcast(ctx, id, ""); err != nil {
			t.Fatal(err)
		}
		resp := deleteBroadcast(t, c, id)
		if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 {
			t.Fatalf("diagnostics = %v, want one warning", resp.Diagnostics)
		}
		w := resp.Diagnostics.Warnings()[0]
		if !strings.Contains(w.Detail(), id) || !strings.Contains(w.Detail(), "deletes only drafts") || strings.Contains(w.Detail(), "WILL STILL BE SENT") {
			t.Errorf("warning = %q: %q", w.Summary(), w.Detail())
		}
		if b, err := c.X.GetBroadcast(ctx, id); err != nil || b.Status == statusDraft {
			t.Errorf("broadcast = %+v, %v, want it kept", b, err)
		}
	})
	// A scheduled broadcast fails to destroy, so it stays in state rather
	// than vanishing while it will still be sent.
	t.Run("scheduled", func(t *testing.T) {
		id := create()
		if err := c.X.SendBroadcast(ctx, id, "in 1 hour"); err != nil {
			t.Fatal(err)
		}
		resp := deleteBroadcast(t, c, id)
		if !resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 0 {
			t.Fatalf("diagnostics = %v, want one error", resp.Diagnostics)
		}
		e := resp.Diagnostics.Errors()[0]
		if !strings.Contains(e.Detail(), id) || !strings.Contains(e.Detail(), "WILL STILL BE SENT") && !strings.Contains(e.Summary(), "WILL STILL BE SENT") || !strings.Contains(e.Detail(), "resend_broadcast_cancel") {
			t.Errorf("error = %q: %q", e.Summary(), e.Detail())
		}
		if b, err := c.X.GetBroadcast(ctx, id); err != nil || b.Status == statusDraft {
			t.Errorf("broadcast = %+v, %v, want it kept", b, err)
		}
	})
	t.Run("draft that fails to delete", func(t *testing.T) {
		id := create()
		s.FailNext(http.MethodDelete, "/broadcasts/", http.StatusUnprocessableEntity, nil,
			`{"statusCode":422,"name":"validation_error","message":"Rejected for the test."}`)
		resp := deleteBroadcast(t, c, id)
		if !resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 0 {
			t.Errorf("diagnostics = %v, want one error", resp.Diagnostics)
		}
	})
}

func TestKnownStatus(t *testing.T) {
	for status, want := range map[string]bool{"queued": true, "scheduled": true, "sending": true, "sent": true, "failed": false, "": false} {
		if got := knownStatus(status); got != want {
			t.Errorf("knownStatus(%q) = %v, want %v", status, got, want)
		}
	}
}

func TestStillPending(t *testing.T) {
	future := time.Now().Add(time.Hour).UTC().Format(time.RFC3339)
	past := time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	for _, tc := range []struct {
		name string
		b    resendx.Broadcast
		want bool
	}{
		{"queued", resendx.Broadcast{Status: "queued"}, true},
		{"scheduled", resendx.Broadcast{Status: "scheduled"}, true},
		{"sent", resendx.Broadcast{Status: "sent"}, false},
		{"sent after its schedule", resendx.Broadcast{Status: "sent", ScheduledAt: &past}, false},
		{"sent with a future schedule", resendx.Broadcast{Status: "sent", ScheduledAt: &future}, true},
		{"sent, natural language schedule", resendx.Broadcast{Status: "sent", ScheduledAt: str("in 1 hour")}, false},
	} {
		if got := stillPending(tc.b); got != tc.want {
			t.Errorf("%s: stillPending = %v, want %v", tc.name, got, tc.want)
		}
	}
}
