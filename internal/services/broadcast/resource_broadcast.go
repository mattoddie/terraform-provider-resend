package broadcast

import (
	"context"
	"fmt"
	"net/url"
	"time"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*broadcastResource)(nil)
	_ resource.ResourceWithConfigure   = (*broadcastResource)(nil)
	_ resource.ResourceWithImportState = (*broadcastResource)(nil)
	_ resource.ResourceWithIdentity    = (*broadcastResource)(nil)
	_ resource.ResourceWithModifyPlan  = (*broadcastResource)(nil)
)

// NewBroadcastResource returns the resend_broadcast resource.
func NewBroadcastResource() resource.Resource { return &broadcastResource{} }

type broadcastResource struct {
	client *clients.Clients
}

func (r *broadcastResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast"
}

func (r *broadcastResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	const clearing = " Removing it from the configuration clears it (the provider sends `null`)."
	const draftOnly = " Updated in place, while the broadcast is a draft."
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a Resend broadcast as a draft: an email sent once to every subscribed " +
			"contact of a segment. The resource never sends it, so an apply cannot send mail by accident; " +
			"send it with the `resend_broadcast_send` action or in the dashboard. Once sent or scheduled, " +
			"Resend allows no changes: Terraform shows the new `status`, plans nothing while the " +
			"configuration is unchanged, and refuses a planned change with an error. Destroying a broadcast " +
			"that is no longer a draft only removes it from state, with a warning, as Resend deletes drafts " +
			"only.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the broadcast, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"segment_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the segment (`resend_segment`) the broadcast is sent to." + draftOnly,
				Required:            true,
				Validators:          nonEmpty,
			},
			"from": schema.StringAttribute{
				MarkdownDescription: "The sender, for example `Acme <news@example.com>`; the address must be on a " +
					"verified domain." + draftOnly,
				Required:   true,
				Validators: nonEmpty,
			},
			"subject": schema.StringAttribute{
				MarkdownDescription: "The subject line." + draftOnly,
				Required:            true,
				Validators:          nonEmpty,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "An internal name for the broadcast, shown in the Resend dashboard; recipients " +
					"do not see it." + draftOnly + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"reply_to": schema.ListAttribute{
				MarkdownDescription: "The reply-to addresses." + draftOnly + clearing,
				ElementType:         types.StringType,
				Optional:            true,
				Validators:          []validator.List{listvalidator.NoNullValues(), listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1))},
			},
			"preview_text": schema.StringAttribute{
				MarkdownDescription: "The preview text shown in the inbox, usually next to or below the " +
					"subject." + draftOnly + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"html": schema.StringAttribute{
				MarkdownDescription: "The HTML body. It may use Resend's contact variables, such as " +
					"`{{{FIRST_NAME|there}}}`, and the unsubscribe link `{{{RESEND_UNSUBSCRIBE_URL}}}`." + draftOnly + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"text": schema.StringAttribute{
				MarkdownDescription: "The plain-text body. When unset, Resend may generate it from `html` " +
					"(again whenever `html` changes) and it is stored here without showing as a change. Set " +
					"it to manage it yourself; removing it later keeps the text as it is." + draftOnly,
				Optional:      true,
				Computed:      true,
				Validators:    nonEmpty,
				PlanModifiers: []planmodifier.String{textFollowsHTML{}},
			},
			"topic_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the topic (`resend_topic`) the broadcast is scoped to: only " +
					"contacts subscribed to it receive it. Without it, every subscribed contact of the " +
					"segment receives it, regardless of topic preferences." + draftOnly + clearing,
				Optional:   true,
				Validators: nonEmpty,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the broadcast: `draft` until it is sent or scheduled, then for " +
					"example `queued` (scheduled) or `sent`. Only drafts can be changed.",
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the broadcast was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

// textFollowsHTML keeps an unconfigured text from state while html is
// unchanged; when html changes Resend may regenerate it, so it is unknown.
type textFollowsHTML struct{}

func (textFollowsHTML) Description(context.Context) string {
	return "Keeps the generated text unless html changes."
}

func (m textFollowsHTML) MarkdownDescription(ctx context.Context) string { return m.Description(ctx) }

func (textFollowsHTML) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if !req.ConfigValue.IsNull() || req.State.Raw.IsNull() || req.Plan.Raw.IsNull() {
		return
	}
	var planHTML, stateHTML types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("html"), &planHTML)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("html"), &stateHTML)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !planHTML.IsUnknown() && planHTML.Equal(stateHTML) {
		resp.PlanValue = req.StateValue
	}
}

func (r *broadcastResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the broadcast, assigned by Resend.")
}

func (r *broadcastResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// ModifyPlan refuses a change to a broadcast that is no longer a draft, which
// Resend would reject. An unchanged configuration plans nothing, whatever the
// status.
func (r *broadcastResource) ModifyPlan(ctx context.Context, req resource.ModifyPlanRequest, resp *resource.ModifyPlanResponse) {
	if req.Plan.Raw.IsNull() || req.State.Raw.IsNull() {
		return
	}
	var plan, state, config broadcastModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if state.Status.ValueString() == statusDraft || state.Status.IsNull() || !plan.contentChanged(state, !config.Text.IsNull()) {
		return
	}
	resp.Diagnostics.AddError("Broadcast cannot be changed",
		fmt.Sprintf("Broadcast %s has status %s; only drafts can be changed. Remove it from configuration or use resend_broadcast_duplicate.",
			state.ID.ValueString(), state.Status.ValueString()))
}

func (r *broadcastResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan broadcastModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// text is unknown when the configuration leaves it to Resend.
	body := &resend.CreateBroadcastRequest{
		SegmentId:   plan.SegmentID.ValueString(),
		From:        plan.From.ValueString(),
		Subject:     plan.Subject.ValueString(),
		Name:        plan.Name.ValueString(),
		ReplyTo:     replyToList(ctx, plan.ReplyTo, &resp.Diagnostics),
		PreviewText: plan.PreviewText.ValueString(),
		Html:        plan.HTML.ValueString(),
		Text:        plan.Text.ValueString(),
		TopicId:     plan.TopicID.ValueString(),
	}
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.SDK.Broadcasts.CreateWithContext(ctx, body)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating broadcast", err)
		return
	}
	id := created.Id

	// The broadcast exists from here on, so state is always saved; if the
	// read-back fails, Terraform taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.Status = types.StringValue(statusDraft)
	state.CreatedAt = types.StringNull()
	if state.Text.IsUnknown() {
		state.Text = types.StringNull()
	}
	defer tfx.SaveCreated(ctx, resp, &state, id)

	// The create response has only the id.
	b, err := r.client.X.GetBroadcast(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new broadcast", err)
		return
	}
	state.setFromAPI(b)
}

func (r *broadcastResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state broadcastModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	b, err := r.client.X.GetBroadcast(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading broadcast", err)
		return
	}
	state.setFromAPI(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, b.ID, &resp.Diagnostics)
}

func (r *broadcastResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state, config broadcastModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	body := resendx.UpdateBroadcastRequest{
		SegmentID:   plan.SegmentID.ValueString(),
		From:        plan.From.ValueString(),
		Subject:     plan.Subject.ValueString(),
		Name:        plan.Name.ValueStringPointer(),
		ReplyTo:     replyToList(ctx, plan.ReplyTo, &resp.Diagnostics),
		PreviewText: plan.PreviewText.ValueStringPointer(),
		HTML:        plan.HTML.ValueStringPointer(),
		TopicID:     plan.TopicID.ValueStringPointer(),
	}
	// text is sent only when the configuration sets it; otherwise Resend keeps
	// or regenerates it.
	if !config.Text.IsNull() {
		body.Text, body.TextSet = config.Text.ValueStringPointer(), true
	}
	if resp.Diagnostics.HasError() {
		return
	}
	if err := r.client.X.UpdateBroadcast(ctx, id, body); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating broadcast", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID, newState.Status, newState.CreatedAt = state.ID, state.Status, state.CreatedAt
	if newState.Text.IsUnknown() {
		newState.Text = state.Text
	}
	b, err := r.client.X.GetBroadcast(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading broadcast after update", err)
	} else {
		newState.setFromAPI(b)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

// Delete deletes a draft. Resend deletes drafts only, so a sent or scheduled
// broadcast is removed from state with a warning and stays in Resend.
func (r *broadcastResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state broadcastModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	_, err := r.client.SDK.Broadcasts.RemoveWithContext(ctx, url.PathEscape(id))
	if err == nil || resendx.IsNotFound(err) {
		return
	}
	// Find out why: a broadcast that is not a draft cannot be deleted.
	if b, getErr := r.client.X.GetBroadcast(ctx, id); getErr == nil && b.Status != statusDraft {
		if knownStatus(b.Status) && stillPending(b) {
			// An error keeps it in state, so a destroy that leaves an email
			// going out cannot look successful.
			resp.Diagnostics.AddError("Broadcast is scheduled and WILL STILL BE SENT",
				fmt.Sprintf("Broadcast %s has status %s and is scheduled to be sent. Resend deletes only drafts, so it "+
					"cannot be destroyed and stays in Terraform state. To stop it, cancel it with the "+
					"resend_broadcast_cancel action (or in the Resend dashboard), which returns it to a draft, then "+
					"destroy it again. To let it go out and stop managing it, use terraform state rm.", id, b.Status))
			return
		}
		if !knownStatus(b.Status) {
			// An unknown status might never change, so refusing would block
			// the destroy for good: warn as before instead.
			resp.Diagnostics.AddWarning("Broadcast left in Resend, and it may still be sent",
				fmt.Sprintf("Broadcast %s has status %s, which the provider does not know, and Resend deletes only "+
					"drafts, so it was removed from Terraform state but still exists in Resend. Check it in the Resend "+
					"dashboard and cancel or delete it there if needed.", id, b.Status))
			return
		}
		resp.Diagnostics.AddWarning("Broadcast left in Resend",
			fmt.Sprintf("Broadcast %s has status %s and Resend deletes only drafts, so it was removed from Terraform state "+
				"but still exists in Resend. Delete it in the Resend dashboard if you want it gone.", id, b.Status))
		return
	}
	tfx.AddError(&resp.Diagnostics, "Deleting broadcast", err)
}

// knownStatus reports whether status is one the provider understands for a
// broadcast that is not a draft.
func knownStatus(status string) bool {
	switch status {
	case "queued", "scheduled", "sending", "sent":
		return true
	}
	return false
}

// stillPending reports whether a broadcast that is not a draft has not been
// sent yet: any status other than sent (queued, scheduled), or a sent status
// with a scheduled_at in the future.
func stillPending(b resendx.Broadcast) bool {
	if b.Status != "sent" {
		return true
	}
	if b.ScheduledAt != nil {
		if at, err := time.Parse(time.RFC3339, *b.ScheduledAt); err == nil && at.After(time.Now()) {
			return true
		}
	}
	return false
}

// ImportState imports by broadcast ID, or by identity. Broadcast names are
// not unique, so the ID is the only key.
func (r *broadcastResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, id string) (string, error) {
		b, err := r.client.X.GetBroadcast(ctx, id)
		return b.ID, err
	})
}
