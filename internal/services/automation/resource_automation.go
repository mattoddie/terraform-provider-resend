package automation

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/booldefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*automationResource)(nil)
	_ resource.ResourceWithConfigure   = (*automationResource)(nil)
	_ resource.ResourceWithImportState = (*automationResource)(nil)
	_ resource.ResourceWithIdentity    = (*automationResource)(nil)
)

// NewAutomationResource returns the resend_automation resource.
func NewAutomationResource() resource.Resource { return &automationResource{} }

type automationResource struct {
	client *clients.Clients
}

func (r *automationResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation"
}

func (r *automationResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a Resend automation: a workflow that an event (`resend_event`) starts " +
			"for a contact, made of steps (send an email, wait, branch on a condition, update the contact, " +
			"...) joined by connections. Steps and connections are JSON in the shape of Resend's API, " +
			"written with `jsonencode`. An automation is created disabled unless `enabled = true`; an " +
			"enabled one sends real email whenever its trigger event is sent.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the automation, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the automation. Updated in place. Resend does not document names " +
					"as unique.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the automation runs when its trigger event is sent (Resend's " +
					"status `enabled`) or not (`disabled`). Defaults to `false`. Updated in place, without " +
					"resending the steps. If `resend_automation_stop` changes the status, the next plan " +
					"changes it back.",
				Optional: true,
				Computed: true,
				Default:  booldefault.StaticBool(false),
			},
			"steps": schema.StringAttribute{
				MarkdownDescription: "The steps, as a JSON array (use `jsonencode`) of 1 to 150 objects with " +
					"`key` (a name, unique in the automation, that connections refer to), `type` (`trigger`, " +
					"`send_email`, `delay`, `wait_for_event`, `condition`, `contact_update`, " +
					"`contact_delete` or `add_to_segment`) and `config` (the step's settings; see the " +
					"examples). Other keys are rejected, as Resend would drop them. The first step is " +
					"usually the `trigger`, whose `config.event_name` names the starting event. Step order " +
					"is kept; key order, spacing and a `config` key set to `null` rather than omitted make " +
					"no difference. Updated in place, together with `connections`.",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{stepsValidator{}},
				PlanModifiers: []planmodifier.String{
					keepEquivalent{equivalent: stepsEquivalent},
				},
			},
			"connections": schema.StringAttribute{
				MarkdownDescription: "How the steps follow each other, as a JSON array (use `jsonencode`) of " +
					"objects with `from` and `to` (step keys) and optional `type`: `default` (the default), " +
					"`condition_met` or `condition_not_met` (branches of a `condition` step), or " +
					"`event_received` or `timeout` (outcomes of a `wait_for_event` step). Other keys are " +
					"rejected. Order, and writing out `type = \"default\"`, make no difference. Use " +
					"`jsonencode([])` for a one-step automation. Updated in place, together with `steps`.",
				Required:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{connectionsValidator{}},
				PlanModifiers: []planmodifier.String{
					keepEquivalent{equivalent: connectionsEquivalent},
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the automation was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *automationResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the automation, assigned by Resend.")
}

func (r *automationResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *automationResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan automationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.client.X.CreateAutomation(ctx, resendx.CreateAutomationRequest{
		Name:        plan.Name.ValueString(),
		Status:      status(plan.Enabled),
		Steps:       json.RawMessage(plan.Steps.ValueString()),
		Connections: json.RawMessage(plan.Connections.ValueString()),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating automation", err)
		return
	}

	// The automation exists from here on, so state is always saved; if the
	// read-back fails, Terraform taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, id)

	// The create response has only the id.
	a, err := r.client.X.GetAutomation(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new automation", err)
		return
	}
	state.setAfterWrite(a, &resp.Diagnostics)
}

func (r *automationResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state automationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.X.GetAutomation(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading automation", err)
		return
	}
	state.setFromAPI(a, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, a.ID, &resp.Diagnostics)
}

// Update sends what changed: the name, the status, and the steps and
// connections, which Resend takes only together.
func (r *automationResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state automationModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	var body resendx.UpdateAutomationRequest
	if !plan.Name.Equal(state.Name) {
		body.Name = plan.Name.ValueString()
	}
	if !plan.Enabled.Equal(state.Enabled) {
		body.Status = status(plan.Enabled)
	}
	if !plan.Steps.Equal(state.Steps) || !plan.Connections.Equal(state.Connections) {
		body.Steps = json.RawMessage(plan.Steps.ValueString())
		body.Connections = json.RawMessage(plan.Connections.ValueString())
	}
	if err := r.client.X.UpdateAutomation(ctx, id, body); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating automation", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID, newState.CreatedAt = state.ID, state.CreatedAt
	a, err := r.client.X.GetAutomation(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading automation after update", err)
	} else {
		newState.setAfterWrite(a, &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *automationResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state automationModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Automations.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting automation", err)
	}
}

// ImportState imports by automation ID, or by identity. Automation names are
// not documented as unique, so the ID is the only key.
func (r *automationResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, id string) (string, error) {
		a, err := r.client.X.GetAutomation(ctx, id)
		return a.ID, err
	})
}
