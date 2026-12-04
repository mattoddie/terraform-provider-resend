package webhook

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
	_ action.Action              = (*eventReplayAction)(nil)
	_ action.ActionWithConfigure = (*eventReplayAction)(nil)
)

// NewWebhookEventReplayAction returns the resend_webhook_event_replay action.
func NewWebhookEventReplayAction() action.Action { return &eventReplayAction{} }

type eventReplayAction struct {
	client *clients.Clients
}

type eventReplayModel struct {
	WebhookID types.String `tfsdk:"webhook_id"`
	EventID   types.String `tfsdk:"event_id"`
}

func (a *eventReplayAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_event_replay"
}

func (a *eventReplayAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Asks Resend to redeliver a webhook event, for example after the endpoint was down. " +
			"Each invocation sends it once more; it does not wait for or report the delivery outcome.",
		Attributes: map[string]schema.Attribute{
			"webhook_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the webhook the event was sent to.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"event_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the event to replay, for example from the `resend_webhook_events` data source.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (a *eventReplayAction) Configure(_ context.Context, req action.ConfigureRequest, resp *action.ConfigureResponse) {
	a.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (a *eventReplayAction) Invoke(ctx context.Context, req action.InvokeRequest, resp *action.InvokeResponse) {
	resp.Diagnostics.Append(tfx.RevalidateAction(ctx, a, req.Config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var config eventReplayModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	webhookID, eventID := config.WebhookID.ValueString(), config.EventID.ValueString()
	if _, err := a.client.SDK.Webhooks.ReplayEventWithContext(ctx, url.PathEscape(webhookID), url.PathEscape(eventID)); err != nil {
		tfx.AddError(&resp.Diagnostics, "Replaying webhook event", err)
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Replay requested for event %s of webhook %s", eventID, webhookID)})
}
