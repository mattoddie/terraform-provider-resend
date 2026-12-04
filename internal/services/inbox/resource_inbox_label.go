package inbox

import (
	"context"
	"fmt"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*labelResource)(nil)
	_ resource.ResourceWithConfigure   = (*labelResource)(nil)
	_ resource.ResourceWithImportState = (*labelResource)(nil)
	_ resource.ResourceWithIdentity    = (*labelResource)(nil)
)

// NewInboxLabelResource returns the resend_inbox_label resource.
func NewInboxLabelResource() resource.Resource { return &labelResource{} }

type labelResource struct {
	client *clients.Clients
}

type labelModel struct {
	ID        types.String            `tfsdk:"id"`
	InboxID   types.String            `tfsdk:"inbox_id"`
	Name      types.String            `tfsdk:"name"`
	Color     tfx.LowercaseEqualValue `tfsdk:"color"`
	CreatedAt types.String            `tfsdk:"created_at"`
}

// setFromAPI copies the API's label into m, keeping a name or color in m that
// differs only by trimming or case.
func (m *labelModel) setFromAPI(l resend.InboxLabel) {
	m.ID = types.StringValue(l.Id)
	m.Name = keepTrimmed(m.Name, l.Name)
	m.Color = caseKept(m.Color, l.Color)
	m.CreatedAt = types.StringValue(l.CreatedAt)
}

var colorPattern = regexp.MustCompile(`^#[0-9A-Fa-f]{6}$`)

func (r *labelResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox_label"
}

func (r *labelResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Manages a label that an inbox's agent and users apply to threads. Destroying it " +
			"removes it from every thread. Import with `<inbox_id>/<label_id>` (the inbox may be an email " +
			"address) or by identity.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the label, assigned by Resend.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"inbox_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the inbox the label is on. **Changing it forces a new label.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The label name: 1 to 64 characters, unique in the inbox ignoring case. Updated in place.",
				Required:            true,
				Validators:          textValidators(maxName),
			},
			"color": schema.StringAttribute{
				MarkdownDescription: "A `#RRGGBB` hex color; case is ignored. When omitted, Resend picks one and it is " +
					"kept from then on. Updated in place.",
				Optional:      true,
				Computed:      true,
				CustomType:    tfx.LowercaseEqualType{},
				Validators:    []validator.String{stringvalidator.RegexMatches(colorPattern, "must be a #RRGGBB hex color")},
				PlanModifiers: []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the label was created, as the API returns it.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
		},
	}
}

func (r *labelResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"inbox_id": identityschema.StringAttribute{RequiredForImport: true, Description: "The ID of the inbox the label is on."},
			"label_id": identityschema.StringAttribute{RequiredForImport: true, Description: "The ID of the label, assigned by Resend."},
		},
	}
}

// removeLabel removes a vanished label from state, setting its identity first
// (see tfx.RemoveResource).
func removeLabel(ctx context.Context, resp *resource.ReadResponse, inboxID, labelID string) {
	setLabelIdentity(ctx, resp.Identity, inboxID, labelID, &resp.Diagnostics)
	resp.State.RemoveResource(ctx)
}

func setLabelIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, inboxID, labelID string, diags *diag.Diagnostics) {
	if identity == nil {
		return
	}
	diags.Append(identity.SetAttribute(ctx, path.Root("inbox_id"), inboxID)...)
	diags.Append(identity.SetAttribute(ctx, path.Root("label_id"), labelID)...)
}

func (r *labelResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// findLabel finds a label in the inbox's list (the API cannot get one). A
// missing inbox is a not-found error.
func (r *labelResource) findLabel(ctx context.Context, inboxID, labelID string) (resend.InboxLabel, bool, error) {
	labels, err := r.client.SDK.Inboxes.Labels.ListWithContext(ctx, inboxID)
	if err != nil {
		return resend.InboxLabel{}, false, err
	}
	for _, l := range labels.Data {
		if l.Id == labelID {
			return l, true, nil
		}
	}
	return resend.InboxLabel{}, false, nil
}

func (r *labelResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan labelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inboxID := plan.InboxID.ValueString()
	created, err := r.client.SDK.Inboxes.Labels.CreateWithContext(ctx, inboxID, &resend.CreateInboxLabelRequest{
		Name:  plan.Name.ValueString(),
		Color: plan.Color.ValueString(),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Creating inbox label", err)
		return
	}

	// The label exists, so state is always saved; a failed read-back taints it.
	state := plan
	state.ID = types.StringValue(created.Id)
	state.Color = tfx.NewLowercaseEqualNull()
	state.CreatedAt = types.StringNull()
	defer func() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		setLabelIdentity(ctx, resp.Identity, inboxID, created.Id, &resp.Diagnostics)
	}()
	l, found, err := r.findLabel(ctx, inboxID, created.Id)
	switch {
	case err != nil:
		tfx.AddError(&resp.Diagnostics, "Reading the new inbox label", err)
	case !found:
		resp.Diagnostics.AddError("Reading the new inbox label", fmt.Sprintf("Label %s is not in the inbox's list of labels.", created.Id))
	default:
		state.Color = plan.Color
		state.setFromAPI(l)
	}
}

// Read removes the resource when the inbox or label is gone.
func (r *labelResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state labelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inboxID := state.InboxID.ValueString()
	l, found, err := r.findLabel(ctx, inboxID, state.ID.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			removeLabel(ctx, resp, inboxID, state.ID.ValueString())
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading inbox label", err)
		return
	}
	if !found {
		removeLabel(ctx, resp, inboxID, state.ID.ValueString())
		return
	}
	state.setFromAPI(l)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	setLabelIdentity(ctx, resp.Identity, inboxID, l.Id, &resp.Diagnostics)
}

func (r *labelResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state labelModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	inboxID, id := state.InboxID.ValueString(), state.ID.ValueString()
	var body resend.UpdateInboxLabelRequest
	dirty := false
	if !sameText(plan.Name, state.Name) {
		body.Name = plan.Name.ValueString()
		dirty = true
	}
	if !plan.Color.IsUnknown() && !plan.Color.IsNull() && !strings.EqualFold(plan.Color.ValueString(), state.Color.ValueString()) {
		body.Color = plan.Color.ValueString()
		dirty = true
	}
	if dirty {
		if _, err := r.client.SDK.Inboxes.Labels.UpdateWithContext(ctx, inboxID, id, &body); err != nil {
			tfx.AddError(&resp.Diagnostics, "Updating inbox label", err)
			return
		}
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	newState.CreatedAt = state.CreatedAt
	if newState.Color.IsUnknown() {
		newState.Color = state.Color
	}
	l, found, err := r.findLabel(ctx, inboxID, id)
	switch {
	case err != nil:
		tfx.AddError(&resp.Diagnostics, "Reading inbox label after update", err)
	case !found:
		resp.Diagnostics.AddError("Reading inbox label after update", fmt.Sprintf("Label %s is not in the inbox's list of labels.", id))
	default:
		newState.setFromAPI(l)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	setLabelIdentity(ctx, resp.Identity, inboxID, id, &resp.Diagnostics)
}

func (r *labelResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state labelModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Inboxes.Labels.RemoveWithContext(ctx, state.InboxID.ValueString(), state.ID.ValueString()); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Deleting inbox label", err)
	}
}

// ImportState imports by "<inbox id or email>/<label id>" or identity; Read
// checks the label exists.
func (r *labelResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	var inboxID, labelID string
	if req.ID == "" {
		if req.Identity == nil {
			resp.Diagnostics.AddError("Missing import identifier", "Neither an import ID nor an identity was supplied.")
			return
		}
		var i, l types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("inbox_id"), &i)...)
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("label_id"), &l)...)
		if resp.Diagnostics.HasError() {
			return
		}
		inboxID, labelID = i.ValueString(), l.ValueString()
	} else {
		parts := strings.Split(req.ID, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("Expected <inbox_id>/<label_id> (the inbox can also be given by email address), got %q.", req.ID))
			return
		}
		in, err := r.client.SDK.Inboxes.GetWithContext(ctx, parts[0])
		if err != nil {
			if resendx.IsNotFound(err) {
				resp.Diagnostics.AddError("Importing "+req.ID+": not found", fmt.Sprintf("No Resend inbox was found for %q.", parts[0]))
				return
			}
			tfx.AddError(&resp.Diagnostics, "Importing "+req.ID, err)
			return
		}
		inboxID, labelID = in.Id, parts[1]
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), labelID)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("inbox_id"), inboxID)...)
	setLabelIdentity(ctx, resp.Identity, inboxID, labelID, &resp.Diagnostics)
}
