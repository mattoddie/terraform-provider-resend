package domain

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*domainDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*domainDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*domainDataSource)(nil)
)

// NewDomainDataSource returns the resend_domain data source.
func NewDomainDataSource() datasource.DataSource { return &domainDataSource{} }

type domainDataSource struct {
	client *clients.Clients
}

type domainDataSourceModel struct {
	ID                types.String `tfsdk:"id"`
	Name              types.String `tfsdk:"name"`
	Region            types.String `tfsdk:"region"`
	Status            types.String `tfsdk:"status"`
	CreatedAt         types.String `tfsdk:"created_at"`
	OpenTracking      types.Bool   `tfsdk:"open_tracking"`
	ClickTracking     types.Bool   `tfsdk:"click_tracking"`
	TrackingSubdomain types.String `tfsdk:"tracking_subdomain"`
	Capabilities      types.Object `tfsdk:"capabilities"`
	Records           types.Map    `tfsdk:"records"`
}

func (d *domainDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (d *domainDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one domain by ID or name, for example to publish its DNS records from " +
			"a configuration that does not manage it. Set exactly one of `id` and `name`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the domain to look up. Exactly one of `id` and `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the domain to look up, in any case. Exactly one of `id` and `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"region": schema.StringAttribute{
				MarkdownDescription: "The region Resend sends the domain's email from, for example `us-east-1`.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The verification status of the domain: `not_started`, `pending`, `verified`, " +
					"`partially_verified`, `partially_failed` or `failed`.",
				Computed: true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the domain was created, as the API returns it.",
				Computed:            true,
			},
			"open_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend tracks opens of emails from the domain; null if " +
					"Resend's response leaves it out.",
				Computed: true,
			},
			"click_tracking": schema.BoolAttribute{
				MarkdownDescription: "Whether Resend tracks clicks on links in HTML emails from the domain; " +
					"null if Resend's response leaves it out.",
				Computed: true,
			},
			"tracking_subdomain": schema.StringAttribute{
				MarkdownDescription: "The subdomain that serves open and click tracking links; null when not set.",
				Computed:            true,
			},
			"capabilities": schema.SingleNestedAttribute{
				MarkdownDescription: "What the domain is set up for.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"sending": schema.StringAttribute{
						MarkdownDescription: "`enabled` or `disabled`.",
						Computed:            true,
					},
					"receiving": schema.StringAttribute{
						MarkdownDescription: "`enabled` or `disabled`.",
						Computed:            true,
					},
				},
			},
			"records": schema.MapNestedAttribute{
				MarkdownDescription: "Every DNS record Resend returns, keyed as in `resend_domain`: " +
					"`spf_mx`, `spf_txt`, `dkim` (or `dkim_1`..`dkim_3` for legacy DKIM), `receiving_mx`, " +
					"`tracking`, `tracking_caa`, and `<kind>_1`, `<kind>_2`, ... for record kinds this " +
					"provider does not know yet. There is no `extra_records`: every record is here.",
				Computed:     true,
				NestedObject: schema.NestedAttributeObject{Attributes: dataSourceRecordAttributes()},
			},
		},
	}
}

// dataSourceRecordAttributes is recordAttributes for data source schemas.
func dataSourceRecordAttributes() map[string]schema.Attribute {
	str := func(name string) schema.Attribute {
		return schema.StringAttribute{MarkdownDescription: recordAttrDescriptions[name], Computed: true}
	}
	return map[string]schema.Attribute{
		"name":     str("name"),
		"type":     str("type"),
		"value":    str("value"),
		"ttl":      str("ttl"),
		"priority": schema.Int64Attribute{MarkdownDescription: recordAttrDescriptions["priority"], Computed: true},
		"status":   str("status"),
	}
}

func (d *domainDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *domainDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *domainDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config domainDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		found, ok, err := findDomainByName(ctx, d.client.X, config.Name.ValueString())
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up domain", err)
			return
		}
		if !ok {
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Domain not found",
				fmt.Sprintf("No Resend domain is named %q.", config.Name.ValueString()))
			return
		}
		id = found.Id
	}
	dom, err := d.client.X.GetDomain(ctx, id)
	if resendx.IsNotFound(err) {
		resp.Diagnostics.AddAttributeError(path.Root("id"), "Domain not found",
			fmt.Sprintf("No Resend domain has the ID %q.", id))
		return
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading domain", err)
		return
	}

	state := domainDataSourceModel{
		ID:                types.StringValue(dom.Id),
		Name:              config.Name, // Keeps the configured spelling.
		Region:            types.StringValue(dom.Region),
		Status:            types.StringValue(dom.Status),
		CreatedAt:         types.StringValue(dom.CreatedAt),
		OpenTracking:      boolOrNull(dom.OpenTracking),
		ClickTracking:     boolOrNull(dom.ClickTracking),
		TrackingSubdomain: tfx.StringOrNull(dom.TrackingSubdomain),
		Capabilities:      capabilitiesValue(dom.Capabilities),
	}
	if state.Name.IsNull() {
		state.Name = types.StringValue(dom.Name)
	}
	records, diags := recordsValue(KeyRecords(dom.Records))
	resp.Diagnostics.Append(diags...)
	state.Records = records
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
