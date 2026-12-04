package template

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

// NewTemplateDuplicateAction returns the resend_template_duplicate action.
func NewTemplateDuplicateAction() action.Action { return &duplicateAction{} }

type duplicateAction struct {
	client *clients.Clients
}

func (a *duplicateAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template_duplicate"
}

func (a *duplicateAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Copies a template into a new unpublished draft; each invocation makes another copy. " +
			"The copy's ID is in the progress message (actions cannot return values); import it " +
			"(`terraform import resend_template.copy <id>`) to manage it.",
		Attributes: map[string]schema.Attribute{
			"template_id": schema.StringAttribute{
				MarkdownDescription: "The ID or alias of the template to copy.",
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
	var config templateActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.TemplateID.ValueString()
	dup, err := a.client.SDK.Templates.DuplicateWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Duplicating template", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Duplicated template %s as new template %s", id, dup.Id)})
}
