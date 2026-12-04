package suppression

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*suppressionsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*suppressionsDataSource)(nil)
)

// NewSuppressionsDataSource returns the resend_suppressions data source.
func NewSuppressionsDataSource() datasource.DataSource { return &suppressionsDataSource{} }

type suppressionsDataSource struct {
	client *clients.Clients
}

type suppressionsDataSourceModel struct {
	Origin       types.String `tfsdk:"origin"`
	Suppressions types.List   `tfsdk:"suppressions"`
}

var suppressionsItemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"email":      tfx.LowercaseEqualType{},
	"origin":     types.StringType,
	"source_id":  types.StringType,
	"created_at": types.StringType,
}

func (d *suppressionsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppressions"
}

func (d *suppressionsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the suppressions, newest first, optionally of one origin.",
		Attributes: map[string]schema.Attribute{
			"origin": schema.StringAttribute{
				MarkdownDescription: "Only list this origin: `manual`, `bounce` or `complaint`. Omit for all.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf(origins...)},
			},
			"suppressions": schema.ListNestedAttribute{
				MarkdownDescription: "The suppressions, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the suppression.", Computed: true},
					"email":      schema.StringAttribute{MarkdownDescription: "The suppressed email address, lower-cased.", Computed: true, CustomType: tfx.LowercaseEqualType{}},
					"origin":     schema.StringAttribute{MarkdownDescription: "Why the address is suppressed: `manual`, `bounce` or `complaint`.", Computed: true},
					"source_id":  schema.StringAttribute{MarkdownDescription: "The event that caused the suppression; null for a `manual` suppression.", Computed: true},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the suppression was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *suppressionsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *suppressionsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config suppressionsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	found, err := listSuppressions(ctx, d.client.SDK, config.Origin.ValueString(), 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing suppressions", err)
		return
	}
	items := []suppressionModel{}
	for _, s := range found {
		m := newModel()
		m.setFromList(s)
		items = append(items, m)
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: suppressionsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	config.Suppressions = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
