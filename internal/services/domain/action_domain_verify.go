package domain

import (
	"context"
	"fmt"
	"net/url"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*domainVerifyAction)(nil)
	_ action.ActionWithConfigure = (*domainVerifyAction)(nil)
)

// NewDomainVerifyAction returns the resend_domain_verify action.
func NewDomainVerifyAction() action.Action { return &domainVerifyAction{} }

type domainVerifyAction struct {
	client *clients.Clients
}

type domainVerifyModel struct {
	DomainID types.String `tfsdk:"domain_id"`
	Scope    types.Set    `tfsdk:"scope"`
}

func (a *domainVerifyAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain_verify"
}

func (a *domainVerifyAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Asks Resend to verify a domain's DNS records again, without waiting for the " +
			"result. Read the outcome from `status` on `resend_domain` or its data source after a refresh; " +
			"to wait, use the `resend_domain_verification` resource. After enabling Forge, set " +
			"`scope = [\"forge\"]` to check only the Forge records.",
		Attributes: map[string]schema.Attribute{
			"domain_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain to verify.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"scope": schema.SetAttribute{
				MarkdownDescription: scopeDescription,
				Optional:            true,
				ElementType:         types.StringType,
				Validators:          scopeValidators(),
			},
		},
	}
}

func (a *domainVerifyAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *domainVerifyAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config domainVerifyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.DomainID.ValueString()
	d, err := a.client.SDK.Domains.GetWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}
	opts, diags := verifyOptions(ctx, config.Scope)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := a.client.SDK.Domains.VerifyWithOptions(ctx, url.PathEscape(id), opts); err != nil {
		tfx.AddError(&resp.Diagnostics, "Requesting domain verification", err)
		return
	}
	msg := fmt.Sprintf("Verification requested for %s", d.Name)
	if len(opts.Scope) > 0 {
		msg += " (scope: " + strings.Join(opts.Scope, ", ") + ")"
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
