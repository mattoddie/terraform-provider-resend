package contactproperty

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
	_ datasource.DataSource              = (*contactPropertiesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*contactPropertiesDataSource)(nil)
)

// NewContactPropertiesDataSource returns the resend_contact_properties data
// source.
func NewContactPropertiesDataSource() datasource.DataSource { return &contactPropertiesDataSource{} }

type contactPropertiesDataSource struct {
	client *clients.Clients
}

type contactPropertiesModel struct {
	ContactProperties types.Dynamic `tfsdk:"contact_properties"`
}

func (d *contactPropertiesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_properties"
}

func (d *contactPropertiesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's custom contact properties, newest first.",
		Attributes: map[string]schema.Attribute{
			"contact_properties": schema.DynamicAttribute{
				MarkdownDescription: "The contact properties, newest first: a tuple of objects with `id`, " +
					"`key`, `type` (`string` or `number`), `created_at` (as the API returns it) and " +
					"`fallback_value` (a string or number by `type`, or null). Dynamically typed because " +
					"`fallback_value` varies in type between properties.",
				Computed: true,
			},
		},
	}
}

func (d *contactPropertiesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *contactPropertiesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	props, err := listProperties(ctx, d.client.SDK)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing contact properties", err)
		return
	}
	elemTypes := make([]attr.Type, len(props))
	elems := make([]attr.Value, len(props))
	for i, p := range props {
		var fallback attr.Value = types.StringNull()
		m := contactPropertyModel{FallbackValue: types.DynamicNull()}
		m.setFromAPI(p)
		if !m.FallbackValue.IsNull() {
			fallback = m.FallbackValue.UnderlyingValue()
		}
		attrs := map[string]attr.Value{
			"id":             types.StringValue(p.Id),
			"key":            types.StringValue(p.Key),
			"type":           types.StringValue(p.Type),
			"fallback_value": fallback,
			"created_at":     types.StringValue(p.CreatedAt),
		}
		attrTypes := make(map[string]attr.Type, len(attrs))
		for k, v := range attrs {
			attrTypes[k] = v.Type(ctx)
		}
		elems[i] = types.ObjectValueMust(attrTypes, attrs)
		elemTypes[i] = elems[i].Type(ctx)
	}
	tuple := types.TupleValueMust(elemTypes, elems)
	resp.Diagnostics.Append(resp.State.Set(ctx, &contactPropertiesModel{ContactProperties: types.DynamicValue(tuple)})...)
}
