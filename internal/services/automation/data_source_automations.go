package automation

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*automationsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*automationsDataSource)(nil)
)

// NewAutomationsDataSource returns the resend_automations data source.
func NewAutomationsDataSource() datasource.DataSource { return &automationsDataSource{} }

type automationsDataSource struct {
	client *clients.Clients
}

type automationsDataSourceModel struct {
	Status      types.String `tfsdk:"status"`
	Automations types.List   `tfsdk:"automations"`
}

type automationsItem struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Status    types.String `tfsdk:"status"`
	CreatedAt types.String `tfsdk:"created_at"`
	UpdatedAt types.String `tfsdk:"updated_at"`
}

var automationsItemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"status":     types.StringType,
	"created_at": types.StringType,
	"updated_at": types.StringType,
}

func (d *automationsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automations"
}

func (d *automationsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's automations, newest first, optionally filtered by status. " +
			"The list has no steps; use the `resend_automation` data source for those.",
		Attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				MarkdownDescription: "Only list automations with this status: `enabled` or `disabled`. Omit " +
					"to list all.",
				Optional: true,
				Validators: []validator.String{
					stringvalidator.OneOf(resend.AutomationStatusEnabled, resend.AutomationStatusDisabled),
				},
			},
			"automations": schema.ListNestedAttribute{
				MarkdownDescription: "The automations, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the automation.", Computed: true},
					"name":       schema.StringAttribute{MarkdownDescription: "The name of the automation.", Computed: true},
					"status":     schema.StringAttribute{MarkdownDescription: "The status: `enabled` or `disabled`.", Computed: true},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the automation was created, as the API returns it.", Computed: true},
					"updated_at": schema.StringAttribute{MarkdownDescription: "When the automation was last changed, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *automationsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *automationsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config automationsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	automations, err := listAutomations(ctx, d.client, config.Status.ValueString(), 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing automations", err)
		return
	}
	items := []automationsItem{}
	for _, a := range automations {
		items = append(items, automationsItem{
			ID: types.StringValue(a.Id), Name: types.StringValue(a.Name), Status: types.StringValue(a.Status),
			CreatedAt: types.StringValue(a.CreatedAt), UpdatedAt: tfx.StringOrNull(a.UpdatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: automationsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	config.Automations = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
