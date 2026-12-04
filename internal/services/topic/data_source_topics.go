package topic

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
	_ datasource.DataSource              = (*topicsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*topicsDataSource)(nil)
)

// NewTopicsDataSource returns the resend_topics data source.
func NewTopicsDataSource() datasource.DataSource { return &topicsDataSource{} }

type topicsDataSource struct {
	client *clients.Clients
}

type topicsDataSourceModel struct {
	Topics types.List `tfsdk:"topics"`
}

var topicsItemAttrTypes = map[string]attr.Type{
	"id":                   types.StringType,
	"name":                 types.StringType,
	"description":          types.StringType,
	"visibility":           types.StringType,
	"default_subscription": types.StringType,
	"created_at":           types.StringType,
}

func (d *topicsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_topics"
}

func (d *topicsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the topics, newest first.",
		Attributes: map[string]schema.Attribute{
			"topics": schema.ListNestedAttribute{
				MarkdownDescription: "The topics, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":          schema.StringAttribute{MarkdownDescription: "The ID of the topic.", Computed: true},
					"name":        schema.StringAttribute{MarkdownDescription: "The name of the topic.", Computed: true},
					"description": schema.StringAttribute{MarkdownDescription: "The description of the topic; null if none.", Computed: true},
					"visibility": schema.StringAttribute{
						MarkdownDescription: "`private` or `public`; null if Resend does not return it.",
						Computed:            true,
					},
					"default_subscription": schema.StringAttribute{
						MarkdownDescription: "Whether new contacts are subscribed by default: `opt_in` or `opt_out`.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the topic was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *topicsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *topicsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	topics, err := listTopics(ctx, d.client.X)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing topics", err)
		return
	}
	items := []topicModel{}
	for _, t := range topics {
		var m topicModel
		m.setFromAPI(t)
		items = append(items, m)
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: topicsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &topicsDataSourceModel{Topics: list})...)
}
