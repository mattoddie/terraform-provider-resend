package automation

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
	_ action.Action              = (*runCancelAction)(nil)
	_ action.ActionWithConfigure = (*runCancelAction)(nil)
)

// NewAutomationRunCancelAction returns the resend_automation_run_cancel
// action.
func NewAutomationRunCancelAction() action.Action { return &runCancelAction{} }

type runCancelAction struct {
	client *clients.Clients
}

type runCancelModel struct {
	AutomationID types.String `tfsdk:"automation_id"`
	RunID        types.String `tfsdk:"run_id"`
}

func (a *runCancelAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation_run_cancel"
}

func (a *runCancelAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Cancels one run of an automation, for example one contact's run that would send " +
			"the wrong email. Its remaining steps are skipped; email already sent stays sent, and the " +
			"automation stays enabled (use `resend_automation_stop` to disable it and cancel all its runs). " +
			"Runs that are `running` or `quota_exceeded` can be cancelled, and cancelling a cancelled run " +
			"succeeds and changes nothing; Resend rejects a run that is `completed`, `failed` or `skipped`.",
		Attributes: map[string]schema.Attribute{
			"automation_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the automation the run belongs to.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"run_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the run to cancel, for example from the `resend_automation_runs` data source.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *runCancelAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *runCancelAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config runCancelModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	automationID, runID := config.AutomationID.ValueString(), config.RunID.ValueString()
	status, err := a.client.X.CancelAutomationRun(ctx, automationID, runID)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Cancelling automation run", err)
		return
	}
	msg := fmt.Sprintf("Cancelled run %s of automation %s", runID, automationID)
	if status != "" {
		msg += fmt.Sprintf("; its status is now %s", status)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
