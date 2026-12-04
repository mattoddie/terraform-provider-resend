package automation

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
	_ action.Action              = (*stopAction)(nil)
	_ action.ActionWithConfigure = (*stopAction)(nil)
)

// NewAutomationStopAction returns the resend_automation_stop action.
func NewAutomationStopAction() action.Action { return &stopAction{} }

type stopAction struct {
	client *clients.Clients
}

// automationActionModel is the configuration of the automation actions.
type automationActionModel struct {
	AutomationID types.String `tfsdk:"automation_id"`
}

func automationIDAttribute(what string) schema.StringAttribute {
	return schema.StringAttribute{
		MarkdownDescription: "The ID of the automation to " + what + ".",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

func (a *stopAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation_stop"
}

func (a *stopAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Stops an automation, for example one that sends the wrong email. Resend may " +
			"also cancel its runs in progress. The progress message shows the status Resend reports " +
			"afterwards (not documented to always be `disabled`). A `resend_automation` managing it shows " +
			"that status on refresh, and the next apply sets it back unless the configuration has `enabled = " +
			"false`.",
		Attributes: map[string]schema.Attribute{
			"automation_id": automationIDAttribute("stop"),
		},
	}
}

func (a *stopAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *stopAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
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
	stopped, err := a.client.SDK.Automations.StopWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Stopping automation", err)
		return
	}
	msg := fmt.Sprintf("Stopped automation %s", id)
	if stopped.Status != "" {
		msg += fmt.Sprintf("; its status is now %s", stopped.Status)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
