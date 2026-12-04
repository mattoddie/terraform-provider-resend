package account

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
	_ action.Action              = (*revokeAction)(nil)
	_ action.ActionWithConfigure = (*revokeAction)(nil)
)

// NewOAuthGrantRevokeAction returns the resend_oauth_grant_revoke action.
func NewOAuthGrantRevokeAction() action.Action { return &revokeAction{} }

type revokeAction struct {
	client *clients.Clients
}

type revokeModel struct {
	GrantID types.String `tfsdk:"grant_id"`
}

func (a *revokeAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_oauth_grant_revoke"
}

func (a *revokeAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Revokes an OAuth grant so its application can no longer use the account. This cannot " +
			"be undone: the application must be authorised again. Find grants with `resend_oauth_grants`.",
		Attributes: map[string]schema.Attribute{
			"grant_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the grant to revoke.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *revokeAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *revokeAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config revokeModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.GrantID.ValueString()
	if err := a.client.X.Do(ctx, http.MethodDelete, "oauth/grants/"+url.PathEscape(id), nil, nil); err != nil {
		tfx.AddError(&resp.Diagnostics, "Revoking OAuth grant", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: "Revoked OAuth grant " + id})
}
