package segment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*segmentListResource)(nil)
	_ list.ListResourceWithConfigure = (*segmentListResource)(nil)
)

// NewSegmentListResource returns the resend_segment list resource.
func NewSegmentListResource() list.ListResource { return &segmentListResource{} }

type segmentListResource struct {
	client *clients.Clients
}

func (l *segmentListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_segment"
}

func (l *segmentListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every segment for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` reads each in full (one request per segment).",
	}
}

func (l *segmentListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *segmentListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	segments, err := listSegments(ctx, l.client.X)
	if err != nil {
		stream.Results = tfx.ListError("Listing segments", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, segments,
		func(s resendx.Segment) (string, string) { return s.ID, s.Name },
		func(s resendx.Segment, result *list.ListResult) {
			l.readResource(ctx, s.ID, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *segmentListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	s, err := l.client.X.GetSegment(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading segment "+id, err)
		return
	}
	m := segmentModel{Filter: jsontypes.NewNormalizedNull()}
	m.setFromAPI(s, &result.Diagnostics)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
