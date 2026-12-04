package automation

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*duplicateAction)(nil)
	_ action.ActionWithConfigure = (*duplicateAction)(nil)
)

// NewAutomationDuplicateAction returns the resend_automation_duplicate action.
func NewAutomationDuplicateAction() action.Action { return &duplicateAction{} }

type duplicateAction struct {
	client *clients.Clients
}

func (a *duplicateAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation_duplicate"
}

func (a *duplicateAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Copies an automation, with its steps and connections, into a new one and " +
			"reports the copy's ID in the progress message, as actions cannot return values. The copy is not " +
			"managed by Terraform; import it (`terraform import resend_automation.copy <id>`) to manage it. " +
			"Each invocation creates another copy.",
		Attributes: map[string]schema.Attribute{
			"automation_id": automationIDAttribute("copy"),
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
	var config automationActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.AutomationID.ValueString()
	dup, err := a.client.SDK.Automations.DuplicateWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Duplicating automation", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Duplicated automation %s as new automation %s", id, dup.Id)})
}
