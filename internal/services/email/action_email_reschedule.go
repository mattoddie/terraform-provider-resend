package email

import (
	"context"
	"fmt"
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
	_ action.Action              = (*rescheduleAction)(nil)
	_ action.ActionWithConfigure = (*rescheduleAction)(nil)
)

// NewEmailRescheduleAction returns the resend_email_reschedule action.
func NewEmailRescheduleAction() action.Action { return &rescheduleAction{} }

type rescheduleAction struct {
	client *clients.Clients
}

type rescheduleModel struct {
	EmailID     types.String `tfsdk:"email_id"`
	ScheduledAt types.String `tfsdk:"scheduled_at"`
}

func (a *rescheduleAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_reschedule"
}

func (a *rescheduleAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Changes when a scheduled email is sent. Resend rejects emails no longer scheduled.",
		Attributes: map[string]schema.Attribute{
			"email_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the scheduled email.",
				Required:            true,
				Validators:          nonEmpty,
			},
			"scheduled_at": schema.StringAttribute{
				MarkdownDescription: "The new send time, up to 30 days ahead: an RFC 3339 timestamp " +
					"(`2026-12-25T09:00:00Z`) or natural language (`in 1 hour`), passed to Resend as is.",
				Required:   true,
				Validators: nonEmpty,
			},
		},
	}
}

func (a *rescheduleAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *rescheduleAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config rescheduleModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, at := config.EmailID.ValueString(), config.ScheduledAt.ValueString()
	body := map[string]string{"scheduled_at": at}
	if err := a.client.X.Do(ctx, http.MethodPatch, "emails/"+url.PathEscape(id), body, nil); err != nil {
		tfx.AddError(&resp.Diagnostics, "Rescheduling email", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Rescheduled %s for %s", id, at)})
}
