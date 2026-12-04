package contactproperty

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*contactPropertyDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*contactPropertyDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*contactPropertyDataSource)(nil)
)

// NewContactPropertyDataSource returns the resend_contact_property data source.
func NewContactPropertyDataSource() datasource.DataSource { return &contactPropertyDataSource{} }

type contactPropertyDataSource struct {
	client *clients.Clients
}

func (d *contactPropertyDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_property"
}

func (d *contactPropertyDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one contact property by ID or key; set exactly one of `id` and `key`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact property to look up. Exactly one of `id` and `key` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"key": schema.StringAttribute{
				MarkdownDescription: "The key of the contact property to look up. Exactly one of `id` and `key` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"type": schema.StringAttribute{MarkdownDescription: "The type of the property's values: `string` or `number`.", Computed: true},
			"fallback_value": schema.DynamicAttribute{
				MarkdownDescription: "The value for contacts that have none, a string or number by `type`; " +
					"null if none.",
				Computed: true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the property was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *contactPropertyDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("key")),
	}
}

func (d *contactPropertyDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *contactPropertyDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config contactPropertyModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var found resend.ContactProperty
	if !config.ID.IsNull() {
		p, err := d.client.SDK.ContactProperties.GetWithContext(ctx, url.PathEscape(config.ID.ValueString()))
		if err != nil {
			if resendx.IsNotFound(err) {
				resp.Diagnostics.AddAttributeError(path.Root("id"), "Contact property not found",
					fmt.Sprintf("No Resend contact property has the ID %q.", config.ID.ValueString()))
				return
			}
			tfx.AddError(&resp.Diagnostics, "Looking up contact property", err)
			return
		}
		found = p
	} else {
		p, ok, err := findByKey(ctx, d.client.SDK, config.Key.ValueString())
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up contact property", err)
			return
		}
		found = p
		if !ok {
			resp.Diagnostics.AddAttributeError(path.Root("key"), "Contact property not found",
				fmt.Sprintf("No Resend contact property has the key %q.", config.Key.ValueString()))
			return
		}
	}
	state := contactPropertyModel{FallbackValue: types.DynamicNull()}
	state.setFromAPI(found)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
