package broadcast

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*sendAction)(nil)
	_ action.ActionWithConfigure = (*sendAction)(nil)
)

// NewBroadcastSendAction returns the resend_broadcast_send action.
func NewBroadcastSendAction() action.Action { return &sendAction{} }

type sendAction struct {
	client *clients.Clients
}

type sendActionModel struct {
	BroadcastID types.String `tfsdk:"broadcast_id"`
	ScheduledAt types.String `tfsdk:"scheduled_at"`
}

func (a *sendAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast_send"
}

func (a *sendAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sends a draft broadcast to its segment, or schedules it. This sends real email " +
			"and cannot be undone once sent; a scheduled broadcast can be cancelled with " +
			"`resend_broadcast_cancel`. Resend rejects a broadcast that was already sent or scheduled. Each " +
			"invocation sends once, so trigger it deliberately (for example from an `action_trigger` for a " +
			"release, or with `terraform apply -invoke`). Refresh the `resend_broadcast` afterwards to see " +
			"its new `status`; it can then no longer be changed.",
		Attributes: map[string]schema.Attribute{
			"broadcast_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the broadcast to send.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"scheduled_at": schema.StringAttribute{
				MarkdownDescription: "When to send, as an ISO 8601 / RFC 3339 timestamp (for example " +
					"`2026-12-25T09:00:00Z`) or in natural language (for example `in 1 hour`), passed to " +
					"Resend as is. Omit to send immediately.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *sendAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *sendAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config sendActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, at := config.BroadcastID.ValueString(), config.ScheduledAt.ValueString()
	if err := a.client.X.SendBroadcast(ctx, id, at); err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending broadcast", err)
		return
	}
	msg := fmt.Sprintf("Sent broadcast %s", id)
	if at != "" {
		msg = fmt.Sprintf("Scheduled broadcast %s for %s", id, at)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
