package inbox

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*agentResource)(nil)
	_ resource.ResourceWithConfigure   = (*agentResource)(nil)
	_ resource.ResourceWithImportState = (*agentResource)(nil)
	_ resource.ResourceWithIdentity    = (*agentResource)(nil)
)

// NewInboxAgentResource returns the resend_inbox_agent resource.
func NewInboxAgentResource() resource.Resource { return &agentResource{} }

type agentResource struct {
	client *clients.Clients
}

type agentModel struct {
	ID           types.String `tfsdk:"id"`
	InboxID      types.String `tfsdk:"inbox_id"`
	Instructions types.String `tfsdk:"instructions"`
	Tone         types.String `tfsdk:"tone"`
	Actions      types.Set    `tfsdk:"actions"`
}

// importedKey marks a just-imported agent in private state, so the next Read
// takes every setting.
const importedKey = "imported"

// setFromAPI copies the API's settings into m. Only settings non-null in m are
// managed; others stay null whatever the API holds, unless all is true (first
// read after import). A managed setting Resend dropped becomes null.
func (m *agentModel) setFromAPI(ctx context.Context, a resend.InboxAgent, all bool, diags *diag.Diagnostics) {
	if all || !m.Instructions.IsNull() {
		m.Instructions = optionalText(m.Instructions, a.Instructions)
	}
	if all || !m.Tone.IsNull() {
		m.Tone = types.StringPointerValue(a.Tone)
	}
	if all || !m.Actions.IsNull() {
		switch {
		case all && len(a.Actions) == 0:
			m.Actions = types.SetNull(types.StringType)
		default:
			set, d := types.SetValueFrom(ctx, types.StringType, append([]string{}, a.Actions...))
			diags.Append(d...)
			m.Actions = set
		}
	}
}

func (r *agentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox_agent"
}

func (r *agentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages an inbox's agent settings: the instructions, tone and actions of the agent " +
			"that handles its threads. The settings always exist, so creating this only applies the " +
			"configuration; use one per inbox.\n\n" +
			"Only configured settings are managed: one left out keeps any dashboard value, and removing a " +
			"configured one clears it. **Destroying it clears the managed settings (instructions and tone removed, " +
			"actions disabled) without restoring earlier values.** Import by inbox ID: the import takes every " +
			"setting, so one left out of the configuration afterwards is cleared by the next apply.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the inbox, the same as `inbox_id`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"inbox_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the inbox. **Changing it forces a new resource.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"instructions": schema.StringAttribute{
				MarkdownDescription: "The agent's instructions, 1 to 4000 characters; surrounding whitespace is " +
					"trimmed. Removing it clears them; when omitted, they are not managed. Updated in place.",
				Optional:   true,
				Validators: textValidators(maxInstructions),
			},
			"tone": schema.StringAttribute{
				MarkdownDescription: "The agent's tone: `concise_professional`, `concise_casual`, " +
					"`expanded_professional` or `expanded_casual`. Removing it clears the tone; when omitted, it is " +
					"not managed. Updated in place.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf(tones...)},
			},
			"actions": schema.SetAttribute{
				MarkdownDescription: "The full set of actions the agent may take, from `draft_reply`, `forward_thread`, " +
					"`add_labels`, `assign_thread`, `mark_as_spam`, `archive` and `move_to_trash`. An empty set or " +
					"removing the argument disables all; omitted from a new resource, they are not managed. Updated " +
					"in place.",
				Optional:    true,
				ElementType: types.StringType,
				Validators: []validator.Set{
					setvalidator.ValueStringsAre(stringvalidator.OneOf(agentActions...)),
				},
			},
		},
	}
}

func (r *agentResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the inbox, the same as `inbox_id`.")
}

func (r *agentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// changes builds the request from state to plan and reports whether it has
// anything: null in plan only clears, a difference sets, null in both or
// unknown is no change.
func changes(ctx context.Context, plan, state agentModel, diags *diag.Diagnostics) (*resend.UpdateInboxAgentRequest, bool) {
	req := &resend.UpdateInboxAgentRequest{}
	dirty := false
	switch {
	case plan.Instructions.IsNull() && !state.Instructions.IsNull():
		req.ClearInstructions()
		dirty = true
	case !plan.Instructions.IsNull() && !sameText(plan.Instructions, state.Instructions):
		v := plan.Instructions.ValueString()
		req.Instructions = &v
		dirty = true
	}
	switch {
	case plan.Tone.IsNull() && !state.Tone.IsNull():
		req.ClearTone()
		dirty = true
	case !plan.Tone.IsNull() && !plan.Tone.IsUnknown() && !plan.Tone.Equal(state.Tone):
		v := plan.Tone.ValueString()
		req.Tone = &v
		dirty = true
	}
	switch {
	case plan.Actions.IsNull() && !state.Actions.IsNull():
		// An empty, non-nil slice disables every action.
		req.Actions = []string{}
		dirty = true
	case !plan.Actions.IsNull() && !plan.Actions.IsUnknown() && !plan.Actions.Equal(state.Actions):
		acts := []string{}
		diags.Append(plan.Actions.ElementsAs(ctx, &acts, false)...)
		req.Actions = acts
		dirty = true
	}
	return req, dirty
}

func newAgentModel() agentModel {
	return agentModel{Actions: types.SetNull(types.StringType)}
}

// apply writes the planned settings and reads them back, for both Create and
// Update since the settings always exist.
func (r *agentResource) apply(ctx context.Context, plan, prior agentModel, readAction, writeAction string, diags *diag.Diagnostics, save func(agentModel)) {
	inboxID := plan.InboxID.ValueString()
	body, dirty := changes(ctx, plan, prior, diags)
	if diags.HasError() {
		return
	}
	if dirty {
		if _, err := r.client.SDK.Inboxes.Agent.UpdateWithContext(ctx, inboxID, body); err != nil {
			tfx.AddError(diags, writeAction, err)
			return
		}
	}

	// If the read-back fails, state keeps what was written.
	state := plan
	state.ID = types.StringValue(inboxID)
	a, err := r.client.SDK.Inboxes.Agent.GetWithContext(ctx, inboxID)
	if err != nil {
		tfx.AddError(diags, readAction, err)
		if dirty {
			save(state)
		}
		return
	}
	state.setFromAPI(ctx, a, false, diags)
	save(state)
}

func (r *agentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, newAgentModel(), "Reading the inbox agent settings", "Setting inbox agent settings", &resp.Diagnostics, func(m agentModel) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		tfx.SetIdentityID(ctx, resp.Identity, m.ID.ValueString(), &resp.Diagnostics)
	})
}

func (r *agentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state agentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	r.apply(ctx, plan, state, "Reading inbox agent settings after update", "Updating inbox agent settings", &resp.Diagnostics, func(m agentModel) {
		resp.Diagnostics.Append(resp.State.Set(ctx, &m)...)
		tfx.SetIdentityID(ctx, resp.Identity, m.ID.ValueString(), &resp.Diagnostics)
	})
}

func (r *agentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	a, err := r.client.SDK.Inboxes.Agent.GetWithContext(ctx, state.InboxID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.InboxID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading inbox agent settings", err)
		return
	}
	// After import there is no configuration yet saying which are managed.
	imported, diags := req.Private.GetKey(ctx, importedKey)
	resp.Diagnostics.Append(diags...)
	state.setFromAPI(ctx, a, len(imported) > 0, &resp.Diagnostics)
	if len(imported) > 0 {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, nil)...)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, state.InboxID.ValueString(), &resp.Diagnostics)
}

// Delete clears the managed settings; the settings object stays with the inbox.
func (r *agentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state agentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cleared := newAgentModel()
	body, dirty := changes(ctx, cleared, state, &resp.Diagnostics)
	if !dirty {
		return
	}
	if _, err := r.client.SDK.Inboxes.Agent.UpdateWithContext(ctx, state.InboxID.ValueString(), body); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Clearing inbox agent settings", err)
	}
}

// ImportState imports by inbox ID or by identity.
func (r *agentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	// The id is the inbox ID: set it on inbox_id too.
	tfx.ImportIDOrIdentity(ctx, req, resp, nil)
	if resp.Diagnostics.HasError() {
		return
	}
	var id types.String
	resp.Diagnostics.Append(resp.State.GetAttribute(ctx, pathID, &id)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, pathInboxID, id)...)
	if !resp.Diagnostics.HasError() && resp.Private != nil {
		resp.Diagnostics.Append(resp.Private.SetKey(ctx, importedKey, []byte("true"))...)
	}
}
