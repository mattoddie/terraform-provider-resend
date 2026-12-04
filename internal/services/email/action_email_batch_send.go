package email

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// maxBatch is the most emails Resend takes in one batch.
const maxBatch = 100

var (
	_ action.Action              = (*batchSendAction)(nil)
	_ action.ActionWithConfigure = (*batchSendAction)(nil)
)

// NewEmailBatchSendAction returns the resend_email_batch_send action.
func NewEmailBatchSendAction() action.Action { return &batchSendAction{} }

type batchSendAction struct {
	client *clients.Clients
}

type batchItemModel struct {
	emailFields
	Template *batchTemplateModel `tfsdk:"template"`
}

type batchModel struct {
	Emails         []batchItemModel `tfsdk:"emails"`
	IdempotencyKey types.String     `tfsdk:"idempotency_key"`
}

func (a *batchSendAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_batch_send"
}

func (a *batchSendAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: fmt.Sprintf("Sends up to %d emails in one request. **Every invocation sends real email**, "+
			"which cannot be recalled. Invoke it deliberately (`terraform apply "+
			"-invoke=action.resend_email_batch_send.<name>`) or from an `action_trigger` on a specific event, never "+
			"on every apply. All or nothing: if Resend rejects one email, none is sent. Emails with "+
			"`scheduled_at` are scheduled rather than sent at once. No attachments; use `resend_email_send` for "+
			"those. The same batch invoked again within 24 hours is "+
			"sent once (see `idempotency_key`). Action arguments are part of the plan: `sensitive()` hides a value "+
			"from output, but a plan saved with `-out` contains every argument.",
			maxBatch),
		Attributes: map[string]schema.Attribute{
			"emails": schema.ListNestedAttribute{
				MarkdownDescription: fmt.Sprintf("The emails to send, 1 to %d. Each takes the same arguments as "+
					"`resend_email_send`, except `attachments` and `idempotency_key`.", maxBatch),
				Required:     true,
				NestedObject: schema.NestedAttributeObject{Attributes: sendEmailAttributes(true)},
				Validators:   []validator.List{listvalidator.SizeBetween(1, maxBatch)},
			},
			"idempotency_key": schema.StringAttribute{
				MarkdownDescription: "One key for the whole batch request. " + idempotencyKeyDescription,
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, 256)},
			},
		},
	}
}

func (a *batchSendAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *batchSendAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config batchModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	body, diags := batchRequest(config)
	resp.Diagnostics.Append(diags...)
	if resp.Diagnostics.HasError() {
		return
	}
	raw, err := canonicalJSON(body)
	if err != nil {
		resp.Diagnostics.AddError("Sending email batch", err.Error())
		return
	}
	ids, err := a.client.X.SendEmailBatch(ctx, raw, idempotencyKey(config.IdempotencyKey, raw))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending email batch", err)
		return
	}
	scheduled := 0
	for _, e := range config.Emails {
		if e.ScheduledAt.ValueString() != "" {
			scheduled++
		}
	}
	msg := fmt.Sprintf("Sent %d emails: %s", len(ids), strings.Join(ids, ", "))
	if scheduled > 0 {
		msg = fmt.Sprintf("Sent %d emails, %d of them scheduled: %s", len(ids), scheduled, strings.Join(ids, ", "))
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: msg})
}
