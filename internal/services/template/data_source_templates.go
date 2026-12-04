package template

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
	_ datasource.DataSource              = (*templatesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*templatesDataSource)(nil)
)

// NewTemplatesDataSource returns the resend_templates data source.
func NewTemplatesDataSource() datasource.DataSource { return &templatesDataSource{} }

type templatesDataSource struct {
	client *clients.Clients
}

type templatesDataSourceModel struct {
	Templates types.List `tfsdk:"templates"`
}

type templatesItemModel struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	Alias       types.String `tfsdk:"alias"`
	Status      types.String `tfsdk:"status"`
	PublishedAt types.String `tfsdk:"published_at"`
	CreatedAt   types.String `tfsdk:"created_at"`
	UpdatedAt   types.String `tfsdk:"updated_at"`
}

var templatesItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"alias":        types.StringType,
	"status":       types.StringType,
	"published_at": types.StringType,
	"created_at":   types.StringType,
	"updated_at":   types.StringType,
}

func (d *templatesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_templates"
}

func (d *templatesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists template summaries, newest first; use `resend_template` for content.",
		Attributes: map[string]schema.Attribute{
			"templates": schema.ListNestedAttribute{
				MarkdownDescription: "The templates, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":    schema.StringAttribute{MarkdownDescription: "The ID of the template.", Computed: true},
					"name":  schema.StringAttribute{MarkdownDescription: "The name of the template.", Computed: true},
					"alias": schema.StringAttribute{MarkdownDescription: "The alias of the template; null if none.", Computed: true},
					"status": schema.StringAttribute{
						MarkdownDescription: "`draft` or `published`.",
						Computed:            true,
					},
					"published_at": schema.StringAttribute{
						MarkdownDescription: "When the template was last published, as the API returns it; null if never.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the template was created, as the API returns it.", Computed: true},
					"updated_at": schema.StringAttribute{MarkdownDescription: "When the template was last changed, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *templatesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *templatesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	templates, err := listTemplates(ctx, d.client.SDK, 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing templates", err)
		return
	}
	items := []templatesItemModel{}
	for _, t := range templates {
		items = append(items, templatesItemModel{
			ID:          types.StringValue(t.Id),
			Name:        types.StringValue(t.Name),
			Alias:       tfx.StringOrNull(t.Alias),
			Status:      types.StringValue(t.Status),
			PublishedAt: types.StringPointerValue(t.PublishedAt),
			CreatedAt:   types.StringValue(t.CreatedAt),
			UpdatedAt:   types.StringValue(t.UpdatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: templatesItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &templatesDataSourceModel{Templates: list})...)
}
