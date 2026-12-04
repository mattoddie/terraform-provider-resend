package domain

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
	_ datasource.DataSource              = (*domainsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*domainsDataSource)(nil)
)

// NewDomainsDataSource returns the resend_domains data source.
func NewDomainsDataSource() datasource.DataSource { return &domainsDataSource{} }

type domainsDataSource struct {
	client *clients.Clients
}

type domainsDataSourceModel struct {
	Status  types.String `tfsdk:"status"`
	Domains types.List   `tfsdk:"domains"`
}

type domainsItemModel struct {
	ID            types.String `tfsdk:"id"`
	Name          types.String `tfsdk:"name"`
	Status        types.String `tfsdk:"status"`
	Region        types.String `tfsdk:"region"`
	CreatedAt     types.String `tfsdk:"created_at"`
	OpenTracking  types.Bool   `tfsdk:"open_tracking"`
	ClickTracking types.Bool   `tfsdk:"click_tracking"`
	Capabilities  types.Object `tfsdk:"capabilities"`
}

var domainsItemAttrTypes = map[string]attr.Type{
	"id":             types.StringType,
	"name":           types.StringType,
	"status":         types.StringType,
	"region":         types.StringType,
	"created_at":     types.StringType,
	"open_tracking":  types.BoolType,
	"click_tracking": types.BoolType,
	"capabilities":   types.ObjectType{AttrTypes: capabilitiesAttrTypes},
}

func (d *domainsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domains"
}

func (d *domainsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's domains, newest first, optionally filtered by status. The " +
			"list has no DNS records; use the `resend_domain` data source for those.",
		Attributes: map[string]schema.Attribute{
			"status": schema.StringAttribute{
				MarkdownDescription: "Only list domains with this verification status: `not_started`, " +
					"`pending`, `verified`, `partially_verified`, `partially_failed` or `failed`. Omit to " +
					"list all.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.OneOf(domainStatuses...)},
			},
			"domains": schema.ListNestedAttribute{
				MarkdownDescription: "The domains, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the domain.", Computed: true},
					"name":       schema.StringAttribute{MarkdownDescription: "The domain name.", Computed: true},
					"status":     schema.StringAttribute{MarkdownDescription: "The verification status of the domain.", Computed: true},
					"region":     schema.StringAttribute{MarkdownDescription: "The region Resend sends the domain's email from.", Computed: true},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the domain was created, as the API returns it.", Computed: true},
					"open_tracking": schema.BoolAttribute{
						MarkdownDescription: "Whether Resend tracks opens of emails from the domain; null if " +
							"Resend's response leaves it out.",
						Computed: true,
					},
					"click_tracking": schema.BoolAttribute{
						MarkdownDescription: "Whether Resend tracks clicks on links in HTML emails from the " +
							"domain; null if Resend's response leaves it out.",
						Computed: true,
					},
					"capabilities": schema.SingleNestedAttribute{
						MarkdownDescription: "What the domain is set up for.",
						Computed:            true,
						Attributes: map[string]schema.Attribute{
							"sending":   schema.StringAttribute{MarkdownDescription: "`enabled` or `disabled`.", Computed: true},
							"receiving": schema.StringAttribute{MarkdownDescription: "`enabled` or `disabled`.", Computed: true},
						},
					},
				}},
			},
		},
	}
}

func (d *domainsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *domainsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var state domainsDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	all, err := listDomains(ctx, d.client.X, 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing domains", err)
		return
	}
	items := []domainsItemModel{}
	for _, dom := range all {
		if !state.Status.IsNull() && dom.Status != state.Status.ValueString() {
			continue
		}
		items = append(items, domainsItemModel{
			ID:            types.StringValue(dom.Id),
			Name:          types.StringValue(dom.Name),
			Status:        types.StringValue(dom.Status),
			Region:        types.StringValue(dom.Region),
			CreatedAt:     types.StringValue(dom.CreatedAt),
			OpenTracking:  boolOrNull(dom.OpenTracking),
			ClickTracking: boolOrNull(dom.ClickTracking),
			Capabilities:  capabilitiesValue(dom.Capabilities),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: domainsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	state.Domains = list
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
