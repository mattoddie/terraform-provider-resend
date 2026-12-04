package webhook

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*webhookResource)(nil)
	_ resource.ResourceWithConfigure   = (*webhookResource)(nil)
	_ resource.ResourceWithImportState = (*webhookResource)(nil)
	_ resource.ResourceWithIdentity    = (*webhookResource)(nil)
)

// NewWebhookResource returns the resend_webhook resource.
func NewWebhookResource() resource.Resource { return &webhookResource{} }

type webhookResource struct {
	client *clients.Clients
}

type webhookModel struct {
	ID            types.String `tfsdk:"id"`
	Endpoint      types.String `tfsdk:"endpoint"`
	Events        types.Set    `tfsdk:"events"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	RotateTrigger types.String `tfsdk:"rotate_signing_secret_trigger"`
	CreatedAt     types.String `tfsdk:"created_at"`
	SigningSecret types.String `tfsdk:"signing_secret"`
}

// setFromAPI copies the API's webhook into m. The rotation trigger is not
// returned; the secret is kept from m when the response has none.
func (m *webhookModel) setFromAPI(h hook, diags *diag.Diagnostics) {
	m.ID = types.StringValue(h.ID)
	m.Endpoint = types.StringValue(h.Endpoint)
	m.Events = eventsSet(h.Events)
	m.Enabled = h.enabled(diags)
	m.CreatedAt = types.StringValue(h.CreatedAt)
	if h.SigningSecret != "" {
		m.SigningSecret = types.StringValue(h.SigningSecret)
	}
}

func (r *webhookResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (r *webhookResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a webhook: an HTTPS endpoint Resend calls for the events you subscribe it " +
			"to. The `signing_secret` is read from Resend (including after an import, or a rotation outside " +
			"Terraform) and kept in state as a sensitive value; see the secrets and state guide.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the webhook, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "The HTTPS URL Resend sends events to. Updated in place.",
				Required:            true,
				Validators:          endpointValidators(),
			},
			"events": schema.SetAttribute{
				MarkdownDescription: "The events to receive, at least one, for example `email.delivered` or " +
					"`domain.updated`. Updated in place. Unknown event names warn and are sent as given for Resend to " +
					"accept or reject.",
				ElementType: types.StringType,
				Required:    true,
				Validators:  eventsValidators(),
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend sends events; `false` pauses the webhook (`disabled` status). " +
					"Defaults to `true`. Updated in place; created with `false`, it is created then disabled.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(true),
			},
			"rotate_signing_secret_trigger": schema.StringAttribute{
				MarkdownDescription: "Any string, such as a date (`\"2026-12\"`). Changing, setting or removing it on an " +
					"existing webhook rotates the signing secret in place and stores the new one in `signing_secret`; " +
					"the old secret stops working at once. Setting it at creation rotates nothing.",
				Optional: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the webhook was created, as the API returns it (for example " +
					"`2023-04-06T23:09:49.093947+00:00`).",
				Computed:      true,
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"signing_secret": schema.StringAttribute{
				MarkdownDescription: "The `whsec_` secret Resend signs events with, to verify requests. Read from Resend " +
					"on every refresh, so it is set after an import and a secret rotated outside Terraform shows as " +
					"a change; to rotate it from Terraform, see `rotate_signing_secret_trigger`. Stored in state in " +
					"plain text: protect your state.",
				Computed:      true,
				Sensitive:     true,
				PlanModifiers: []planmodifier.String{keepSecretUnlessRotated{}},
			},
		},
	}
}

// keepSecretUnlessRotated plans signing_secret as its state value unless
// rotate_signing_secret_trigger changes; on create it stays unknown. Read
// refreshes the state value from the API first.
type keepSecretUnlessRotated struct{}

func (keepSecretUnlessRotated) Description(context.Context) string {
	return "Keeps the signing secret unless rotate_signing_secret_trigger changes."
}

func (m keepSecretUnlessRotated) MarkdownDescription(ctx context.Context) string {
	return m.Description(ctx)
}

func (keepSecretUnlessRotated) PlanModifyString(ctx context.Context, req planmodifier.StringRequest, resp *planmodifier.StringResponse) {
	if req.State.Raw.IsNull() || req.Plan.Raw.IsNull() || !req.PlanValue.IsUnknown() {
		return // Being created or destroyed, or already decided.
	}
	var planTrigger, stateTrigger types.String
	resp.Diagnostics.Append(req.Plan.GetAttribute(ctx, path.Root("rotate_signing_secret_trigger"), &planTrigger)...)
	resp.Diagnostics.Append(req.State.GetAttribute(ctx, path.Root("rotate_signing_secret_trigger"), &stateTrigger)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if !planTrigger.Equal(stateTrigger) {
		return // Rotated by the apply: stays unknown.
	}
	resp.PlanValue = req.StateValue
}

func (r *webhookResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the webhook, assigned by Resend.")
}

func (r *webhookResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *webhookResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var events []string
	resp.Diagnostics.Append(plan.Events.ElementsAs(ctx, &events, false)...)
	if resp.Diagnostics.HasError() {
		return
	}

	created, err := r.client.SDK.Webhooks.CreateWithContext(ctx, &resend.CreateWebhookRequest{
		Endpoint: plan.Endpoint.ValueString(),
		Events:   events,
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating webhook", err)
		return
	}

	// The webhook exists from here on, so state is always saved.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.SigningSecret = types.StringValue(created.SigningSecret)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)

	// The API creates webhooks enabled and takes no status on create.
	if !plan.Enabled.ValueBool() {
		disabled := statusDisabled
		if _, err := r.client.SDK.Webhooks.UpdateWithContext(ctx, url.PathEscape(created.Id), &resend.UpdateWebhookRequest{Status: &disabled}); err != nil {
			tfx.AddError(&resp.Diagnostics, "Disabling the new webhook", err)
			// The webhook is enabled; say so in state.
			state.Enabled = types.BoolValue(true)
		}
	}

	// The create response has only the id and secret.
	h, err := r.client.SDK.Webhooks.GetWithContext(ctx, url.PathEscape(created.Id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new webhook", err)
		return
	}
	state.setFromAPI(hookFromWebhook(h), &resp.Diagnostics)
}

func (r *webhookResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	h, err := r.client.SDK.Webhooks.GetWithContext(ctx, url.PathEscape(state.ID.ValueString()))
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading webhook", err)
		return
	}
	// rotate_signing_secret_trigger is not returned and keeps its state;
	// signing_secret does too if a response leaves it out.
	state.setFromAPI(hookFromWebhook(h), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, h.Id, &resp.Diagnostics)
}

func (r *webhookResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state webhookModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()

	if !plan.Endpoint.Equal(state.Endpoint) || !plan.Events.Equal(state.Events) || !plan.Enabled.Equal(state.Enabled) {
		var events []string
		resp.Diagnostics.Append(plan.Events.ElementsAs(ctx, &events, false)...)
		if resp.Diagnostics.HasError() {
			return
		}
		endpoint, st := plan.Endpoint.ValueString(), status(plan.Enabled.ValueBool())
		if _, err := r.client.SDK.Webhooks.UpdateWithContext(ctx, url.PathEscape(id), &resend.UpdateWebhookRequest{
			Endpoint: &endpoint,
			Events:   events,
			Status:   &st,
		}); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating webhook", err)
			return
		}
	}

	// Without rotation, keep the state secret; the read-back below refreshes
	// it.
	newState := plan
	newState.SigningSecret = state.SigningSecret
	if !plan.RotateTrigger.Equal(state.RotateTrigger) {
		secret, err := r.client.SDK.Webhooks.RotateSigningSecretWithContext(ctx, url.PathEscape(id))
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Rotating webhook signing secret", err)
			// Save the other changes but keep the old trigger, so the next
			// apply rotates again.
			newState.RotateTrigger = state.RotateTrigger
		} else {
			newState.SigningSecret = types.StringValue(secret.SigningSecret)
		}
	}

	h, err := r.client.SDK.Webhooks.GetWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading webhook after update", err)
		if newState.SigningSecret.IsUnknown() {
			newState.SigningSecret = types.StringNull()
		}
		resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
		tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
		return
	}
	newState.setFromAPI(hookFromWebhook(h), &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *webhookResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state webhookModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Webhooks.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting webhook", err)
	}
}

// ImportState imports by webhook ID or identity.
func (r *webhookResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, nil)
}
