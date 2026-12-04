// Package broadcast implements Resend broadcasts: the resend_broadcast
// resource (a draft that is edited until it is sent), the resend_broadcast
// and resend_broadcasts data sources, the resend_broadcast list resource and
// the resend_broadcast_send, resend_broadcast_cancel and
// resend_broadcast_duplicate actions.
package broadcast

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// statusDraft is the only status in which Resend lets a broadcast be changed
// or deleted.
const statusDraft = "draft"

// broadcastModel is the model of the resend_broadcast resource and data
// source.
type broadcastModel struct {
	ID          types.String `tfsdk:"id"`
	SegmentID   types.String `tfsdk:"segment_id"`
	From        types.String `tfsdk:"from"`
	Subject     types.String `tfsdk:"subject"`
	Name        types.String `tfsdk:"name"`
	ReplyTo     types.List   `tfsdk:"reply_to"`
	PreviewText types.String `tfsdk:"preview_text"`
	HTML        types.String `tfsdk:"html"`
	Text        types.String `tfsdk:"text"`
	TopicID     types.String `tfsdk:"topic_id"`
	Status      types.String `tfsdk:"status"`
	CreatedAt   types.String `tfsdk:"created_at"`
}

// setFromAPI copies what the API returns for a broadcast. A known empty
// reply_to in m is kept, as Resend returns none for it.
func (m *broadcastModel) setFromAPI(b resendx.Broadcast) {
	m.ID = types.StringValue(b.ID)
	m.SegmentID = types.StringValue(b.SegmentID)
	m.From = types.StringValue(b.From)
	m.Subject = types.StringValue(b.Subject)
	m.Name = optString(b.Name)
	m.ReplyTo = replyToValue(b.ReplyTo, m.ReplyTo)
	m.PreviewText = optString(b.PreviewText)
	m.HTML = optString(b.HTML)
	m.Text = optString(b.Text)
	m.TopicID = optString(b.TopicID)
	m.Status = types.StringValue(b.Status)
	m.CreatedAt = types.StringValue(b.CreatedAt)
}

// contentChanged reports whether the user-settable attributes differ, m being
// the plan. An unknown planned value counts as unchanged: Update rejects the
// change at apply time if the broadcast is no longer a draft. withText is
// false when text is left to Resend, so generated text is no change. reply_to
// null and [] are equal.
func (m broadcastModel) contentChanged(o broadcastModel, withText bool) bool {
	scalars := []struct{ plan, state types.String }{
		{m.SegmentID, o.SegmentID}, {m.From, o.From}, {m.Subject, o.Subject}, {m.Name, o.Name},
		{m.PreviewText, o.PreviewText}, {m.HTML, o.HTML}, {m.TopicID, o.TopicID},
	}
	if withText {
		scalars = append(scalars, struct{ plan, state types.String }{m.Text, o.Text})
	}
	for _, s := range scalars {
		if s.plan.IsUnknown() {
			return false
		}
	}
	if m.ReplyTo.IsUnknown() {
		return false
	}
	for _, e := range m.ReplyTo.Elements() {
		if e.IsUnknown() {
			return false
		}
	}
	for _, s := range scalars {
		if !s.plan.Equal(s.state) {
			return true
		}
	}
	return !m.ReplyTo.Equal(o.ReplyTo) && (len(m.ReplyTo.Elements()) > 0 || len(o.ReplyTo.Elements()) > 0)
}

// optString maps an optional API string to Terraform: the API does not tell
// unset from empty, so both are null (validators forbid "" in configuration).
func optString(api *string) types.String {
	if api == nil || *api == "" {
		return types.StringNull()
	}
	return types.StringValue(*api)
}

// replyToValue maps the API's reply_to to a list; none is null unless prior
// is a known empty list, which is kept.
func replyToValue(api []string, prior types.List) types.List {
	if len(api) == 0 {
		if !prior.IsNull() && !prior.IsUnknown() && len(prior.Elements()) == 0 {
			return prior
		}
		return types.ListNull(types.StringType)
	}
	elems := make([]attr.Value, len(api))
	for i, a := range api {
		elems[i] = types.StringValue(a)
	}
	return types.ListValueMust(types.StringType, elems)
}

// replyToList returns the addresses in a reply_to list; none is nil.
func replyToList(ctx context.Context, replyTo types.List, diags *diag.Diagnostics) []string {
	var addrs []string
	diags.Append(replyTo.ElementsAs(ctx, &addrs, false)...)
	return addrs
}

// listBroadcasts returns up to max broadcasts in the account, newest first;
// max <= 0 means all. List items carry no content.
func listBroadcasts(ctx context.Context, x *resendx.Client, max int) ([]resendx.Broadcast, error) {
	return tfx.ListUpTo(ctx, max, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.Broadcast, bool, error) {
		return x.ListBroadcasts(ctx, opts)
	}, func(b resendx.Broadcast) string { return b.ID })
}

// displayName is what a broadcast is called in lists: its name, or else its
// subject, or else its id (list items may carry no subject).
func displayName(b resendx.Broadcast) string {
	switch {
	case b.Name != nil && *b.Name != "":
		return *b.Name
	case b.Subject != "":
		return b.Subject
	}
	return b.ID
}
