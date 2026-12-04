package contactproperty

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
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
	_ resource.Resource                = (*contactPropertyResource)(nil)
	_ resource.ResourceWithConfigure   = (*contactPropertyResource)(nil)
	_ resource.ResourceWithImportState = (*contactPropertyResource)(nil)
	_ resource.ResourceWithIdentity    = (*contactPropertyResource)(nil)
)

// NewContactPropertyResource returns the resend_contact_property resource.
func NewContactPropertyResource() resource.Resource { return &contactPropertyResource{} }

type contactPropertyResource struct {
	client *clients.Clients
}

type contactPropertyModel struct {
	ID            types.String  `tfsdk:"id"`
	Key           types.String  `tfsdk:"key"`
	Type          types.String  `tfsdk:"type"`
	FallbackValue types.Dynamic `tfsdk:"fallback_value"`
	CreatedAt     types.String  `tfsdk:"created_at"`
}

// setFromAPI copies what the API returns for a contact property, matching the
// fallback against m's (plan or state).
func (m *contactPropertyModel) setFromAPI(p resend.ContactProperty) {
	m.ID = types.StringValue(p.Id)
	m.Key = types.StringValue(p.Key)
	m.Type = types.StringValue(p.Type)
	m.FallbackValue = fallbackValue(p.Type, p.FallbackValue, m.FallbackValue)
	m.CreatedAt = types.StringValue(p.CreatedAt)
}

func (r *contactPropertyResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_property"
}

func (r *contactPropertyResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a Resend contact property: a custom field on contacts, such as a city " +
			"or plan, usable as a merge variable in templates and broadcasts. Only `fallback_value` can " +
			"change after creation. Built-in properties such as `first_name` are not managed here.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact property, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"key": schema.StringAttribute{
				MarkdownDescription: "The property's key, used in contacts and as the merge variable: 1 to " +
					"50 letters, digits and underscores. Expected to be unique in the account (not checked). " +
					"**Changing it forces a new property**, losing the values contacts hold. It can also be " +
					"used to import the property.",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.RegexMatches(keyRegexp, "must match "+keyPattern)},
			},
			"type": schema.StringAttribute{
				MarkdownDescription: "The type of the property's values: `string` or `number`. **Changing it forces " +
					"a new property.**",
				Required:      true,
				PlanModifiers: []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:    []validator.String{stringvalidator.OneOf(typeString, typeNumber)},
			},
			"fallback_value": schema.DynamicAttribute{
				MarkdownDescription: "The value for contacts that have none: a string for a `string` " +
					"property or a number for a `number` one, checked against `type` (hence dynamically " +
					"typed). Omit for no fallback. Updated in place; removing it clears it.",
				Optional:   true,
				Validators: []validator.Dynamic{fallbackValidator{}},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the property was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *contactPropertyResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the contact property, assigned by Resend.")
}

func (r *contactPropertyResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *contactPropertyResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contactPropertyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fallback := fallbackRequest(plan.FallbackValue, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	created, err := r.client.SDK.ContactProperties.CreateWithContext(ctx, &resend.CreateContactPropertyRequest{
		Key:           plan.Key.ValueString(),
		Type:          plan.Type.ValueString(),
		FallbackValue: fallback,
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating contact property", err)
		return
	}

	// The property exists from here on, so state is always saved; if the
	// read-back fails, Terraform taints it.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, created.Id)

	// The create response has only the id; read the property back.
	p, err := r.client.SDK.ContactProperties.GetWithContext(ctx, url.PathEscape(created.Id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new contact property", err)
		return
	}
	state.setFromAPI(p)
}

func (r *contactPropertyResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contactPropertyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	p, err := r.client.SDK.ContactProperties.GetWithContext(ctx, url.PathEscape(state.ID.ValueString()))
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading contact property", err)
		return
	}
	state.setFromAPI(p)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, p.Id, &resp.Diagnostics)
}

func (r *contactPropertyResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state contactPropertyModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	fallback := fallbackRequest(plan.FallbackValue, &resp.Diagnostics)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	// The SDK sends a nil fallback as an explicit null, which clears it.
	if _, err := r.client.SDK.ContactProperties.UpdateWithContext(ctx, &resend.UpdateContactPropertyRequest{
		Id:            url.PathEscape(id),
		FallbackValue: fallback,
	}); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating contact property", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	p, err := r.client.SDK.ContactProperties.GetWithContext(ctx, url.PathEscape(id))
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading contact property after update", err)
	} else {
		newState.setFromAPI(p)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *contactPropertyResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contactPropertyModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.ContactProperties.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting contact property", err)
	}
}

// ImportState imports by ID or by key, or by identity.
func (r *contactPropertyResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, idOrKey string) (string, error) {
		return lookupID(ctx, r.client.SDK, idOrKey)
	})
}
