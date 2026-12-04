package event

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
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
			"is mostly for testing automations. The same event, contact and payload invoked again within 24 hours " +
			"starts no new runs (see `idempotency_key`).",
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
				MarkdownDescription: "The `Idempotency-Key`, 1 to 256 characters. Defaults to the hex `sha256` of the " +
					"canonical JSON request, so the same event, contact and payload sent again within Resend's " +
					"24-hour window starts no new automation runs, and the provider can safely retry after network " +
					"or server errors. Set your own key, such as one that identifies the event in your system " +
					"(`order/123`), to send an identical event again within the window, or to start runs once even " +
					"if the payload changes. Resend scopes keys to the event and the contact (`contact_id` and " +
					"`email` count as different contacts); a repeat returns the first response and starts no runs, " +
					"even with a different payload.",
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
	if err := a.client.X.SendEvent(ctx, raw, idempotencyKey(config.IdempotencyKey, raw)); err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending event", err)
		return
	}
	who := body.Email
	if body.ContactId != "" {
		who = "contact " + body.ContactId
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Sent event %s for %s", body.Event, who)})
}

// idempotencyKey returns the explicit key, or by default the hex SHA-256 of
// the JSON request body (json.Marshal sorts payload keys, so equal requests
// give equal keys).
func idempotencyKey(explicit types.String, body []byte) string {
	if k := explicit.ValueString(); k != "" {
		return k
	}
	sum := sha256.Sum256(body)
	return hex.EncodeToString(sum[:])
}
