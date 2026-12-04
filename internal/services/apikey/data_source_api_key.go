package apikey

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*apiKeyDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*apiKeyDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*apiKeyDataSource)(nil)
)

// NewAPIKeyDataSource returns the resend_api_key data source.
func NewAPIKeyDataSource() datasource.DataSource { return &apiKeyDataSource{} }

type apiKeyDataSource struct {
	client *clients.Clients
}

type apiKeyDataSourceModel struct {
	ID         types.String `tfsdk:"id"`
	Name       types.String `tfsdk:"name"`
	CreatedAt  types.String `tfsdk:"created_at"`
	LastUsedAt types.String `tfsdk:"last_used_at"`
}

func (d *apiKeyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (d *apiKeyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one API key by ID or name; set exactly one of `id` and `name`. Resend " +
			"never returns a key's token, permission or domain.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the API key to look up. Exactly one of `id` and `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the API key to look up. Names are not unique: more than " +
					"one match is an error, so use `id` then. Exactly one of `id` and `name` must be set.",
				Optional: true,
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the key was created, as the API returns it.",
				Computed:            true,
			},
			"last_used_at": schema.StringAttribute{
				MarkdownDescription: "When the key was last used, as the API returns it; null if it never was.",
				Computed:            true,
			},
		},
	}
}

func (d *apiKeyDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *apiKeyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *apiKeyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config apiKeyDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	keys, err := listAPIKeys(ctx, d.client.SDK)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Looking up API key", err)
		return
	}
	matches := keys[:0:0]
	for _, k := range keys {
		if (!config.ID.IsNull() && k.Id == config.ID.ValueString()) ||
			(config.ID.IsNull() && k.Name == config.Name.ValueString()) {
			matches = append(matches, k)
		}
	}
	switch {
	case len(matches) == 0 && config.ID.IsNull():
		resp.Diagnostics.AddAttributeError(path.Root("name"), "API key not found",
			fmt.Sprintf("No Resend API key is named %q.", config.Name.ValueString()))
		return
	case len(matches) == 0:
		resp.Diagnostics.AddAttributeError(path.Root("id"), "API key not found",
			fmt.Sprintf("No Resend API key has the ID %q.", config.ID.ValueString()))
		return
	case len(matches) > 1:
		resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous API key name",
			fmt.Sprintf("More than one Resend API key is named %q (%d keys). Look the key up by id instead.",
				config.Name.ValueString(), len(matches)))
		return
	}
	k := matches[0]
	state := apiKeyDataSourceModel{
		ID:         types.StringValue(k.Id),
		Name:       types.StringValue(k.Name),
		CreatedAt:  types.StringValue(k.CreatedAt),
		LastUsedAt: lastUsedAt(k),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
