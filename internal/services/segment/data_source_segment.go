package segment

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*segmentDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*segmentDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*segmentDataSource)(nil)
)

// NewSegmentDataSource returns the resend_segment data source.
func NewSegmentDataSource() datasource.DataSource { return &segmentDataSource{} }

type segmentDataSource struct {
	client *clients.Clients
}

func (d *segmentDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_segment"
}

func (d *segmentDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a segment by `id` or `name` (exactly one). A name shared by several " +
			"segments is an error; use `id` then.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The segment's ID.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The segment's exact name.",
				Optional:            true,
				Computed:            true,
			},
			"filter": schema.StringAttribute{
				MarkdownDescription: "The filter conditions as compact JSON; null if none.",
				Computed:            true,
				CustomType:          jsontypes.NormalizedType{},
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the segment was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *segmentDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *segmentDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *segmentDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config segmentModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		segments, err := listSegments(ctx, d.client.X)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up segment", err)
			return
		}
		var matches []resendx.Segment
		for _, s := range segments {
			if s.Name == config.Name.ValueString() {
				matches = append(matches, s)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Segment not found",
				fmt.Sprintf("No Resend segment has the name %q.", config.Name.ValueString()))
			return
		case 1:
			id = matches[0].ID
		default:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous segment name",
				fmt.Sprintf("More than one Resend segment has the name %q (%d segments). Look the segment up by id instead.",
					config.Name.ValueString(), len(matches)))
			return
		}
	}

	// List items carry no filter.
	s, err := d.client.X.GetSegment(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Segment not found",
				fmt.Sprintf("No Resend segment has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up segment", err)
		return
	}
	state := segmentModel{Filter: jsontypes.NewNormalizedNull()}
	state.setFromAPI(s, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
