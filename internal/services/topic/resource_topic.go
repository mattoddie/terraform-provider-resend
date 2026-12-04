package topic

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringdefault"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*topicResource)(nil)
	_ resource.ResourceWithConfigure   = (*topicResource)(nil)
	_ resource.ResourceWithImportState = (*topicResource)(nil)
	_ resource.ResourceWithIdentity    = (*topicResource)(nil)
)

// NewTopicResource returns the resend_topic resource.
func NewTopicResource() resource.Resource { return &topicResource{} }

type topicResource struct {
	client *clients.Clients
}

type topicModel struct {
	ID                  types.String `tfsdk:"id"`
	Name                types.String `tfsdk:"name"`
	Description         types.String `tfsdk:"description"`
	Visibility          types.String `tfsdk:"visibility"`
	DefaultSubscription types.String `tfsdk:"default_subscription"`
	CreatedAt           types.String `tfsdk:"created_at"`
}

// setFromAPI copies the API's topic into m. A missing visibility keeps m's
// value (null in a fresh model).
func (m *topicModel) setFromAPI(t resendx.Topic) {
	m.ID = types.StringValue(t.ID)
	m.Name = types.StringValue(t.Name)
	m.Description = descriptionValue(t.Description)
	if v := visibilityValue(t.Visibility); !v.IsNull() {
		m.Visibility = v
	}
	m.DefaultSubscription = types.StringValue(t.DefaultSubscription)
	m.CreatedAt = types.StringValue(t.CreatedAt)
}

func (r *topicResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_topic"
}

func (r *topicResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a topic: a subscription list contacts opt in to or out of, which broadcasts " +
			"can be sent to.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the topic, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The topic name, 1 to 50 characters. Updated in place. Not necessarily unique.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, nameMax)},
			},
			"description": schema.StringAttribute{
				MarkdownDescription: "A description, 1 to 200 characters. Updated in place; removing it clears it.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthBetween(1, descriptionMax)},
			},
			"visibility": schema.StringAttribute{
				MarkdownDescription: "`private` (only you; the default) or `public` (contacts can manage their " +
					"subscription on the unsubscribe page). Updated in place. Kept from configuration if Resend returns " +
					"none.",
				Optional:   true,
				Computed:   true,
				Default:    stringdefault.StaticString(defaultVisibility),
				Validators: []validator.String{stringvalidator.OneOf("public", "private")},
			},
			"default_subscription": schema.StringAttribute{
				MarkdownDescription: "Whether new contacts start subscribed: `opt_in` (subscribed unless they opt out) " +
					"or `opt_out` (not subscribed unless they opt in). **Changing it forces a new topic.**",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.OneOf("opt_in", "opt_out")},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the topic was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *topicResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the topic, assigned by Resend.")
}

func (r *topicResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *topicResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan topicModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id, err := r.client.X.CreateTopic(ctx, resendx.CreateTopicRequest{
		Name:                plan.Name.ValueString(),
		DefaultSubscription: plan.DefaultSubscription.ValueString(),
		Description:         plan.Description.ValueStringPointer(),
		Visibility:          plan.Visibility.ValueString(),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating topic", err)
		return
	}

	// The topic exists, so state is always saved; a failed read-back taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, id)

	// The create response has only the id.
	t, err := r.client.X.GetTopic(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new topic", err)
		return
	}
	state.setFromAPI(t)
}

func (r *topicResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state topicModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	t, err := r.client.X.GetTopic(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading topic", err)
		return
	}
	state.setFromAPI(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, t.ID, &resp.Diagnostics)
}

func (r *topicResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state topicModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	// A null description clears it.
	if err := r.client.X.UpdateTopic(ctx, id, resendx.UpdateTopicRequest{
		Name:        plan.Name.ValueString(),
		Description: plan.Description.ValueStringPointer(),
		Visibility:  plan.Visibility.ValueString(),
	}); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating topic", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	t, err := r.client.X.GetTopic(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading topic after update", err)
	} else {
		newState.setFromAPI(t)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *topicResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state topicModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Topics.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting topic", err)
	}
}

// ImportState imports by topic ID or identity; names are not unique.
func (r *topicResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, id string) (string, error) {
		t, err := r.client.X.GetTopic(ctx, id)
		return t.ID, err
	})
}
