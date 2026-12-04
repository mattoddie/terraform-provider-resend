package template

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
	_ action.Action              = (*publishAction)(nil)
	_ action.ActionWithConfigure = (*publishAction)(nil)
)

// NewTemplatePublishAction returns the resend_template_publish action.
func NewTemplatePublishAction() action.Action { return &publishAction{} }

type publishAction struct {
	client *clients.Clients
}

type templateActionModel struct {
	TemplateID types.String `tfsdk:"template_id"`
}

func (a *publishAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template_publish"
}

func (a *publishAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Publishes a template's latest saved version so it is used to send; harmless if " +
			"nothing is new. Use it with `publish = false` on `resend_template` to choose when to publish. Refresh " +
			"afterwards to see the new `status` and `has_unpublished_versions` (no change is planned).",
		Attributes: map[string]schema.Attribute{
			"template_id": schema.StringAttribute{
				MarkdownDescription: "The ID or alias of the template to publish.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *publishAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *publishAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config templateActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.TemplateID.ValueString()
	if _, err := a.client.SDK.Templates.PublishWithContext(ctx, url.PathEscape(id)); err != nil {
		tfx.AddError(&resp.Diagnostics, "Publishing template", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Published template %s", id)})
}
