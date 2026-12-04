package email

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action              = (*sendAction)(nil)
	_ action.ActionWithConfigure = (*sendAction)(nil)
)

// NewEmailSendAction returns the resend_email_send action.
func NewEmailSendAction() action.Action { return &sendAction{} }

type sendAction struct {
	client *clients.Clients
}

type sendModel struct {
	emailFields
	Template       *sendTemplateModel `tfsdk:"template"`
	Attachments    []attachmentModel  `tfsdk:"attachments"`
	ScheduledAt    types.String       `tfsdk:"scheduled_at"`
	IdempotencyKey types.String       `tfsdk:"idempotency_key"`
}

func (a *sendAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_send"
}

func (a *sendAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sends or schedules one email. **Every invocation sends real email**, which cannot be " +
			"recalled. Invoke it deliberately (`terraform apply -invoke=action.resend_email_send.<name>`) or from " +
			"an `action_trigger` on a specific event such as `after_create` of a `resend_domain_verification`, " +
			"never on every apply. The same email invoked again within 24 hours is sent once (see " +
			"`idempotency_key`). Action arguments are part of the plan: `sensitive()` hides a value from output, " +
			"but a plan saved with `-out` contains every argument.",
		Attributes: sendEmailAttributes(false),
	}
}

func (a *sendAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *sendAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config sendModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := sendRequest(ctx, config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, err := canonicalJSON(body)
	if err != nil {
		resp.Diagnostics.AddError("Sending email", err.Error())
		return
	}
	id, err := a.client.X.SendEmail(ctx, raw, idempotencyKey(config.IdempotencyKey, raw))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending email", err)
		return
	}
	msg := "Sent " + id
	if at := config.ScheduledAt.ValueString(); at != "" {
		msg = fmt.Sprintf("Scheduled %s for %s", id, at)
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
