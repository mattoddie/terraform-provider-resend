package email

import (
	"context"
	"net/http"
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

// NewEmailCancelAction returns the resend_email_cancel action.
func NewEmailCancelAction() action.Action { return &cancelAction{} }

type cancelAction struct {
	client *clients.Clients
}

type cancelModel struct {
	EmailID types.String `tfsdk:"email_id"`
}

func (a *cancelAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_cancel"
}

func (a *cancelAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Cancels a scheduled email. Resend rejects emails no longer scheduled; a canceled " +
			"email cannot be rescheduled.",
		Attributes: map[string]schema.Attribute{
			"email_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the scheduled email.",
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
	var config cancelModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.EmailID.ValueString()
	if err := a.client.X.Do(ctx, http.MethodPost, "emails/"+url.PathEscape(id)+"/cancel", nil, nil); err != nil {
		tfx.AddError(&resp.Diagnostics, "Canceling email", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: "Canceled " + id})
}
