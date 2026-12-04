package apikey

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
	_ datasource.DataSource              = (*apiKeysDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*apiKeysDataSource)(nil)
)

// NewAPIKeysDataSource returns the resend_api_keys data source.
func NewAPIKeysDataSource() datasource.DataSource { return &apiKeysDataSource{} }

type apiKeysDataSource struct {
	client *clients.Clients
}

type apiKeysDataSourceModel struct {
	APIKeys types.List `tfsdk:"api_keys"`
}

type apiKeysItemModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	CreatedAt  types.String `tfsdk:"created_at"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
}

var apiKeysItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"created_at":   types.StringType,
	"last_used_at": types.StringType,
}

func (d *apiKeysDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_keys"
}

func (d *apiKeysDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's API keys, newest first. Resend never returns a key's " +
			"token, permission or domain.",
		Attributes: map[string]schema.Attribute{
			"api_keys": schema.ListNestedAttribute{
				MarkdownDescription: "The API keys, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the API key.", Computed: true},
					"name":       schema.StringAttribute{MarkdownDescription: "The name of the API key.", Computed: true},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the key was created, as the API returns it.", Computed: true},
					"last_used_at": schema.StringAttribute{
						MarkdownDescription: "When the key was last used, as the API returns it; null if it never was.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *apiKeysDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *apiKeysDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	keys, err := listAPIKeys(ctx, d.client.SDK)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing API keys", err)
		return
	}
	items := []apiKeysItemModel{}
	for _, k := range keys {
		items = append(items, apiKeysItemModel{
			ID:         types.StringValue(k.Id),
			Name:       types.StringValue(k.Name),
			CreatedAt:  types.StringValue(k.CreatedAt),
			LastUsedAt: lastUsedAt(k),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: apiKeysItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &apiKeysDataSourceModel{APIKeys: list})...)
}
