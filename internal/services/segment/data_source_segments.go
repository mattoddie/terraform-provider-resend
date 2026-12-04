package segment

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*segmentsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*segmentsDataSource)(nil)
)

// NewSegmentsDataSource returns the resend_segments data source.
func NewSegmentsDataSource() datasource.DataSource { return &segmentsDataSource{} }

type segmentsDataSource struct {
	client *clients.Clients
}

type segmentsDataSourceModel struct {
	Segments types.List `tfsdk:"segments"`
}

type segmentsItem struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	CreatedAt types.String `tfsdk:"created_at"`
}

var segmentsItemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"created_at": types.StringType,
}

func (d *segmentsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_segments"
}

func (d *segmentsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the segments, newest first, without filters; use `resend_segment` for a filter.",
		Attributes: map[string]schema.Attribute{
			"segments": schema.ListNestedAttribute{
				MarkdownDescription: "The segments, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the segment.", Computed: true},
					"name":       schema.StringAttribute{MarkdownDescription: "The name of the segment.", Computed: true},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the segment was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *segmentsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *segmentsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	segments, err := listSegments(ctx, d.client.X)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing segments", err)
		return
	}
	items := []segmentsItem{}
	for _, s := range segments {
		items = append(items, segmentsItem{
			ID: types.StringValue(s.ID), Name: types.StringValue(s.Name), CreatedAt: types.StringValue(s.CreatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: segmentsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &segmentsDataSourceModel{Segments: list})...)
}
