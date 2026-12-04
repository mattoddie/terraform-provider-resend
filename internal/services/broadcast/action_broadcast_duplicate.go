package broadcast

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*duplicateAction)(nil)
	_ action.ActionWithConfigure = (*duplicateAction)(nil)
)

// NewBroadcastDuplicateAction returns the resend_broadcast_duplicate action.
func NewBroadcastDuplicateAction() action.Action { return &duplicateAction{} }

type duplicateAction struct {
	client *clients.Clients
}

func (a *duplicateAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast_duplicate"
}

func (a *duplicateAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Copies a broadcast, in any status, into a new draft: the way to resend the " +
			"same content. It reports the copy's ID in the progress message, as actions cannot return " +
			"values. The copy is not managed by Terraform; import it (`terraform import " +
			"resend_broadcast.copy <id>`) to manage it. Each invocation creates another copy.",
		Attributes: map[string]schema.Attribute{
			"broadcast_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the broadcast to copy.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *duplicateAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *duplicateAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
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
	dup, err := a.client.SDK.Broadcasts.DuplicateWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Duplicating broadcast", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Duplicated broadcast %s as new draft broadcast %s", id, dup.Id)})
}
