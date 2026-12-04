package event

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/actionvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/action/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ action.Action                     = (*sendAction)(nil)
	_ action.ActionWithConfigure        = (*sendAction)(nil)
	_ action.ActionWithConfigValidators = (*sendAction)(nil)
)

// NewEventSendAction returns the resend_event_send action.
func NewEventSendAction() action.Action { return &sendAction{} }

type sendAction struct {
	client *clients.Clients
}

type sendActionModel struct {
	Event     types.String  `tfsdk:"event"`
	ContactID types.String  `tfsdk:"contact_id"`
	Email     types.String  `tfsdk:"email"`
	Payload   types.Dynamic `tfsdk:"payload"`

	IdempotencyKey types.String `tfsdk:"idempotency_key"`
}

func (a *sendAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_send"
}

func (a *sendAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sends an event for one contact, starting or resuming the `resend_automation`s that " +
			"use it, which may send the contact real email. Invoke it deliberately (`terraform apply -invoke`); it " +
			"is mostly for testing automations. Each invocation sends the event again, unless it sets an " +
			"`idempotency_key` Resend has already accepted for that event and contact within 24 hours.",
		Attributes: map[string]schema.Attribute{
			"event": schema.StringAttribute{
				MarkdownDescription: "The name of the event to send, for example `user.created` (see `resend_event`).",
				Required:            true,
				Validators:          nonEmpty,
			},
			"contact_id": schema.StringAttribute{
				MarkdownDescription: "The contact's ID. Exactly one of `contact_id` and `email` must be set.",
				Optional:            true,
				Validators:          nonEmpty,
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "The contact's email address. Exactly one of `contact_id` and `email` must be set.",
				Optional:            true,
				Validators:          nonEmpty,
			},
			"payload": schema.DynamicAttribute{
				MarkdownDescription: "The payload, an object such as `{ plan = \"pro\", seats = 3 }`, sent as JSON with " +
					"types kept. Automations read it as `event.<property>`.",
				Optional:   true,
				Validators: []validator.Dynamic{objectPayload{}},
			},
			"idempotency_key": schema.StringAttribute{
				MarkdownDescription: "The `Idempotency-Key`, 1 to 256 characters, for sending an event at most once. " +
					"Set a key that identifies the event in your system (`order/123`): Resend then starts runs for " +
					"it once, and a repeat within 24 hours, even with a different payload, starts no new runs and " +
					"is reported as a warning. Resend scopes keys to the event and the contact (`contact_id` and " +
					"`email` count as different contacts). When unset, each invocation uses a new random key, kept " +
					"for its retries, so the provider can safely retry after network or server errors without " +
					"sending twice, and invoking the action again sends the event again.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthBetween(1, 256)},
			},
		},
	}
}

func (a *sendAction) ConfigValidators(context.Context) []action.ConfigValidator {
	return []action.ConfigValidator{
		actionvalidator.ExactlyOneOf(path.MatchRoot("contact_id"), path.MatchRoot("email")),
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
	var config sendActionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	payload, err := payloadObject(ctx, config.Payload)
	if err != nil {
		resp.Diagnostics.AddAttributeError(path.Root("payload"), "Invalid payload", err.Error())
		return
	}
	body := &resend.SendEventRequest{
		Event:     config.Event.ValueString(),
		ContactId: config.ContactID.ValueString(),
		Email:     config.Email.ValueString(),
		Payload:   payload,
	}
	raw, err := json.Marshal(body)
	if err != nil {
		resp.Diagnostics.AddError("Sending event", "Encoding the request: "+err.Error())
		return
	}
	key, err := idempotencyKey(config.IdempotencyKey)
	if err != nil {
		resp.Diagnostics.AddError("Sending event", "Generating an idempotency key: "+err.Error())
		return
	}
	httpResp, err := a.client.X.SendEvent(ctx, raw, key)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending event", err)
		return
	}
	who := body.Email
	if body.ContactId != "" {
		who = "contact " + body.ContactId
	}
	if httpResp != nil && httpResp.Header.Get("Idempotent-Replayed") == "true" {
		msg := fmt.Sprintf("Resend already accepted event %s for %s with idempotency key %q within the last "+
			"24 hours, so no new automation runs started.", body.Event, who, key)
		resp.SendProgress(action.InvokeProgressEvent{Message: "Not sent again: " + msg})
		resp.Diagnostics.AddWarning("Event already sent", msg+" Use another idempotency_key to send it again.")
		return
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Sent event %s for %s", body.Event, who)})
}

// idempotencyKey returns the explicit key, or by default a random UUID
// (version 4). The key is made once per invocation, so the transport's
// retries of that request reuse it and cannot send the event twice, while
// another invocation gets a new key and sends again.
func idempotencyKey(explicit types.String) (string, error) {
	if k := explicit.ValueString(); k != "" {
		return k, nil
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:]), nil
}
