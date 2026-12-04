package contact

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*contactSegmentListResource)(nil)
	_ list.ListResourceWithConfigure = (*contactSegmentListResource)(nil)
)

// NewContactSegmentListResource returns the resend_contact_segment list
// resource.
func NewContactSegmentListResource() list.ListResource { return &contactSegmentListResource{} }

type contactSegmentListResource struct {
	client *clients.Clients
}

// contactListParentConfig is the config of a list resource of one contact's
// associations.
type contactListParentConfig struct {
	ContactID types.String `tfsdk:"contact_id"`
}

// contactIDAttribute is the contact_id argument of a list resource of one
// contact's associations, described by what.
func contactIDAttribute(what string) listschema.StringAttribute {
	return listschema.StringAttribute{
		MarkdownDescription: "The contact whose " + what + " to list: its ID, or its email address, which " +
			"costs one more request to look up the ID. Required.",
		Required:   true,
		Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
	}
}

func (l *contactSegmentListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_segment"
}

func (l *contactSegmentListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists the segments one contact is in, so `terraform query` can generate `import` " +
			"blocks for its memberships. Each result is named after the segment. `include_resource = true` costs " +
			"no extra requests.",
		Attributes: map[string]listschema.Attribute{
			"contact_id": contactIDAttribute("segment memberships"),
		},
	}
}

func (l *contactSegmentListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *contactSegmentListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config contactListParentConfig
	diags := req.Config.Get(ctx, &config)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	cid, err := contactID(ctx, l.client.SDK, config.ContactID.ValueString())
	if err != nil {
		stream.Results = tfx.ListError("Looking up contact "+config.ContactID.ValueString(), err)
		return
	}
	segments, err := tfx.ListUpTo(ctx, int(req.Limit), func(ctx context.Context, opts *resend.ListOptions) ([]resend.Segment, bool, error) {
		resp, err := l.client.SDK.Contacts.Segments.ListWithOptions(ctx, &resend.ListContactSegmentsRequest{ContactId: url.PathEscape(cid)}, opts)
		return resp.Data, resp.HasMore, err
	}, func(s resend.Segment) string { return s.Id })
	if err != nil {
		stream.Results = tfx.ListError("Listing the contact's segments", err)
		return
	}
	stream.Results = tfx.ListResultsWithIdentity(ctx, req, segments,
		func(s resend.Segment) (map[string]string, string) {
			return map[string]string{"contact_id": cid, "segment_id": s.Id}, s.Name
		},
		func(s resend.Segment, result *list.ListResult) {
			m := contactSegmentModel{
				ID:        types.StringValue(pairID(cid, s.Id)),
				ContactID: types.StringValue(cid),
				SegmentID: types.StringValue(s.Id),
			}
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
