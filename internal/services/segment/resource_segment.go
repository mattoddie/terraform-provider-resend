package segment

import (
	"context"
	"encoding/json"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*segmentResource)(nil)
	_ resource.ResourceWithConfigure   = (*segmentResource)(nil)
	_ resource.ResourceWithImportState = (*segmentResource)(nil)
	_ resource.ResourceWithIdentity    = (*segmentResource)(nil)
)

// NewSegmentResource returns the resend_segment resource.
func NewSegmentResource() resource.Resource { return &segmentResource{} }

type segmentResource struct {
	client *clients.Clients
}

type segmentModel struct {
	ID        types.String         `tfsdk:"id"`
	Name      types.String         `tfsdk:"name"`
	Filter    jsontypes.Normalized `tfsdk:"filter"`
	CreatedAt types.String         `tfsdk:"created_at"`
}

// setFromAPI copies the API's segment into m, keeping m's filter if it is
// equivalent JSON.
func (m *segmentModel) setFromAPI(s resendx.Segment, diags *diag.Diagnostics) {
	m.ID = types.StringValue(s.ID)
	m.Name = types.StringValue(s.Name)
	m.Filter = filterValue(s.Filter, m.Filter, diags)
	m.CreatedAt = types.StringValue(s.CreatedAt)
}

func (r *segmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_segment"
}

func (r *segmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a segment: a group of contacts to send broadcasts to (Segments replace " +
			"audiences). Add contacts with `resend_contact_segment` or, in bulk, the `resend_contact_import` " +
			"action.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the segment, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The segment name. Updated in place. Not necessarily unique.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"filter": schema.StringAttribute{
				MarkdownDescription: "The filter conditions as a JSON object (use `jsonencode`). The syntax is " +
					"undocumented: copy it from an existing segment via the `resend_segment` data source. Key order " +
					"and spacing are ignored. Omit for no filter (an empty object or `null` is rejected). **Changing, " +
					"adding or removing it forces a new segment.**",
				Optional:   true,
				CustomType: jsontypes.NormalizedType{},
				Validators: []validator.String{objectValidator{}},
				PlanModifiers: []planmodifier.String{
					keepEquivalentJSON{},
					stringplanmodifier.RequiresReplace(),
				},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the segment was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *segmentResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = tfx.IDIdentitySchema("The ID of the segment, assigned by Resend.")
}

func (r *segmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (r *segmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan segmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var filter json.RawMessage
	if !plan.Filter.IsNull() {
		filter = json.RawMessage(plan.Filter.ValueString())
	}
	id, err := r.client.X.CreateSegment(ctx, resendx.CreateSegmentRequest{Name: plan.Name.ValueString(), Filter: filter})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating segment", err)
		return
	}

	// The segment exists, so state is always saved; a failed read-back taints it.
	state := plan
	state.ID = types.StringValue(id)
	state.CreatedAt = types.StringNull()
	defer tfx.SaveCreated(ctx, resp, &state, id)

	// The create response lacks filter and created_at.
	s, err := r.client.X.GetSegment(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading the new segment", err)
		return
	}
	state.setFromAPI(s, &resp.Diagnostics)
}

func (r *segmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state segmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	s, err := r.client.X.GetSegment(ctx, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			tfx.RemoveResource(ctx, resp, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading segment", err)
		return
	}
	state.setFromAPI(s, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	tfx.SetIdentityID(ctx, resp.Identity, s.ID, &resp.Diagnostics)
}

// Update renames the segment; every other change forces a new one.
func (r *segmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state segmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := state.ID.ValueString()
	if err := r.client.X.UpdateSegment(ctx, id, resendx.UpdateSegmentRequest{Name: plan.Name.ValueString()}); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating segment", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	s, err := r.client.X.GetSegment(ctx, id)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading segment after update", err)
	} else {
		newState.setFromAPI(s, &resp.Diagnostics)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	tfx.SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}

func (r *segmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state segmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Segments.RemoveWithContext(ctx, url.PathEscape(state.ID.ValueString())); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting segment", err)
	}
}

// ImportState imports by segment ID or identity; names may not be unique.
func (r *segmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	tfx.ImportIDOrIdentity(ctx, req, resp, func(ctx context.Context, id string) (string, error) {
		s, err := r.client.X.GetSegment(ctx, id)
		return s.ID, err
	})
}
