package event

import (
	"context"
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
}

func (a *sendAction) Metadata(_ context.Context, req action.MetadataRequest, resp *action.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event_send"
}

func (a *sendAction) Schema(_ context.Context, _ action.SchemaRequest, resp *action.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Sends an event for one contact, starting or resuming the `resend_automation`s that " +
			"use it, which may send the contact real email. Each invocation sends once, so invoke it deliberately " +
			"(`terraform apply -invoke`); it is mostly for testing automations.",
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
	if _, err := a.client.SDK.Events.SendWithContext(ctx, body); err != nil {
		tfx.AddError(&resp.Diagnostics, "Sending event", err)
		return
	}
	who := body.Email
	if body.ContactId != "" {
		who = "contact " + body.ContactId
	}
	resp.SendProgress(action.InvokeProgressEvent{Message: fmt.Sprintf("Sent event %s for %s", body.Event, who)})
}
