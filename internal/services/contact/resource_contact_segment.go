package contact

import (
	"context"
	"fmt"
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
	_ resource.Resource                = (*contactSegmentResource)(nil)
	_ resource.ResourceWithConfigure   = (*contactSegmentResource)(nil)
	_ resource.ResourceWithImportState = (*contactSegmentResource)(nil)
	_ resource.ResourceWithIdentity    = (*contactSegmentResource)(nil)
)

// NewContactSegmentResource returns the resend_contact_segment resource.
func NewContactSegmentResource() resource.Resource { return &contactSegmentResource{} }

type contactSegmentResource struct {
	client *clients.Clients
}

type contactSegmentModel struct {
	ID        types.String `tfsdk:"id"`
	ContactID types.String `tfsdk:"contact_id"`
	SegmentID types.String `tfsdk:"segment_id"`
}

func (r *contactSegmentResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_segment"
}

func (r *contactSegmentResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Puts a contact in a segment. Destroying it takes the contact out of the " +
			"segment; both stay. A contact removed from the segment outside Terraform is added back on the " +
			"next apply. Creating it for a contact already in the segment is an error, so Terraform never " +
			"takes over (and later removes) a membership it did not create: import it instead, with " +
			"`<contact_id>/<segment_id>` (the contact may be given by email) or by identity.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "`<contact_id>/<segment_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"contact_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact. **Changing it forces a new resource.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"segment_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the segment. **Changing it forces a new resource.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (r *contactSegmentResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = pairIdentitySchema("segment_id", "The ID of the segment.")
}

func (r *contactSegmentResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// Create adds the contact to the segment, unless it is in it already. Every
// attribute is known from the configuration, so nothing is read back.
func (r *contactSegmentResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan contactSegmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cid, sid := plan.ContactID.ValueString(), plan.SegmentID.ValueString()
	// Never take over an existing membership: only an import does. The add
	// itself succeeds for a contact already in the segment.
	in, err := r.inSegment(ctx, cid, sid)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Checking whether the contact is in the segment", err)
		return
	}
	if in {
		resp.Diagnostics.AddError("Contact already in segment",
			fmt.Sprintf("Contact %s is already in segment %s. To manage the membership with Terraform, import it: "+
				"terraform import resend_contact_segment.<name> %s", cid, sid, pairID(cid, sid)))
		return
	}
	if _, err := r.client.SDK.Contacts.Segments.AddWithContext(ctx, &resend.AddContactSegmentRequest{
		ContactId: url.PathEscape(cid), SegmentId: url.PathEscape(sid),
	}); err != nil {
		tfx.AddError(&resp.Diagnostics, "Adding contact to segment", err)
		return
	}
	plan.ID = types.StringValue(pairID(cid, sid))
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
	setPairIdentity(ctx, resp.Identity, "segment_id", cid, sid, &resp.Diagnostics)
}

// Read lists the contact's segments: when the contact is gone or not in the
// segment, the resource is removed from state.
func (r *contactSegmentResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state contactSegmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cid, sid := state.ContactID.ValueString(), state.SegmentID.ValueString()
	found, err := r.inSegment(ctx, cid, sid)
	if err != nil {
		if resendx.IsNotFound(err) {
			removePair(ctx, resp, "segment_id", cid, sid)
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading the contact's segments", err)
		return
	}
	if !found {
		removePair(ctx, resp, "segment_id", cid, sid)
		return
	}
	state.ID = types.StringValue(pairID(cid, sid))
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	setPairIdentity(ctx, resp.Identity, "segment_id", cid, sid, &resp.Diagnostics)
}

// inSegment lists the contact's segments and reports whether sid is one. A
// missing contact is a not-found error.
func (r *contactSegmentResource) inSegment(ctx context.Context, cid, sid string) (bool, error) {
	segments, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Segment, bool, error) {
		resp, err := r.client.SDK.Contacts.Segments.ListWithOptions(ctx, &resend.ListContactSegmentsRequest{ContactId: url.PathEscape(cid)}, opts)
		return resp.Data, resp.HasMore, err
	}, func(s resend.Segment) string { return s.Id })
	if err != nil {
		return false, err
	}
	for _, s := range segments {
		if s.Id == sid {
			return true, nil
		}
	}
	return false, nil
}

// Update is never called with a change: both attributes force replacement.
func (r *contactSegmentResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan contactSegmentModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &plan)...)
}

func (r *contactSegmentResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state contactSegmentModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	if _, err := r.client.SDK.Contacts.Segments.RemoveWithContext(ctx, &resend.RemoveContactSegmentRequest{
		ContactId: url.PathEscape(state.ContactID.ValueString()), SegmentId: url.PathEscape(state.SegmentID.ValueString()),
	}); err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Removing contact from segment", err)
	}
}

// ImportState imports by "<contact_id>/<segment_id>" or by identity.
func (r *contactSegmentResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importPair(ctx, req, resp, r.client.SDK, "segment_id")
}
