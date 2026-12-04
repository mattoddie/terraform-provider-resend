package broadcast

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*cancelAction)(nil)
	_ action.ActionWithConfigure = (*cancelAction)(nil)
)

// NewBroadcastCancelAction returns the resend_broadcast_cancel action.
func NewBroadcastCancelAction() action.Action { return &cancelAction{} }

type cancelAction struct {
	client *clients.Clients
}

// broadcastActionModel is the model of the actions that take only a broadcast.
type broadcastActionModel struct {
	BroadcastID types.String `tfsdk:"broadcast_id"`
}

func (a *cancelAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast_cancel"
}

func (a *cancelAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Cancels a scheduled broadcast before Resend sends it; Resend rejects one that " +
			"is not scheduled. Refresh the `resend_broadcast` afterwards to see its new `status`.",
		Attributes: map[string]schema.Attribute{
			"broadcast_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the scheduled broadcast to cancel.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *cancelAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *cancelAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config broadcastActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.BroadcastID.ValueString()
	if _, err := a.client.SDK.Broadcasts.CancelWithContext(ctx, url.PathEscape(id)); err != nil {
		tfx.AddError(&resp.Diagnostics, "Canceling broadcast", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Canceled broadcast %s", id)})
}
