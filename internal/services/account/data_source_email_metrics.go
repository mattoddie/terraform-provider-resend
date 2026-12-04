package account

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*metricsDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*metricsDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*metricsDataSource)(nil)
)

// metricNames are the metrics GET /emails/metrics computes.
var metricNames = []string{
	resend.MetricReceived, resend.MetricDelivered, resend.MetricComplained, resend.MetricSuppressed,
	resend.MetricBounced, resend.MetricBouncedTransient, resend.MetricBouncedPermanent,
	resend.MetricBouncedUndetermined, resend.MetricOpened, resend.MetricClicked, resend.MetricUnsubscribed,
	resend.MetricDeliveryDelayed, resend.MetricFailed, resend.MetricSent, resend.MetricUniqueOpened,
	resend.MetricUniqueClicked, resend.MetricDeliveryRate, resend.MetricOpenRate, resend.MetricClickRate,
	resend.MetricBounceRate, resend.MetricComplaintRate, resend.MetricUnsubscribeRate,
}

var dimensionNames = []string{
	resend.MetricsDimensionPeriod, resend.MetricsDimensionDomain, resend.MetricsDimensionEmail, resend.MetricsDimensionBroadcast,
}

var granularities = []string{
	resend.MetricsGranularityHourly, resend.MetricsGranularityDaily, resend.MetricsGranularityWeekly, resend.MetricsGranularityMonthly,
}

// maxFilterIDs is the most IDs each of domain_id, email_id and broadcast_id
// takes.
const maxFilterIDs = 100

// NewEmailMetricsDataSource returns the resend_email_metrics data source.
func NewEmailMetricsDataSource() datasource.DataSource { return &metricsDataSource{} }

type metricsDataSource struct {
	client *clients.Clients
}

type metricsRowModel struct {
	Period        types.String             `tfsdk:"period"`
	DomainID      types.String             `tfsdk:"domain_id"`
	DomainName    types.String             `tfsdk:"domain_name"`
	EmailID       types.String             `tfsdk:"email_id"`
	BroadcastID   types.String             `tfsdk:"broadcast_id"`
	BroadcastName types.String             `tfsdk:"broadcast_name"`
	Metrics       map[string]types.Float64 `tfsdk:"metrics"`
}

type metricsModel struct {
	StartDate   types.String             `tfsdk:"start_date"`
	EndDate     types.String             `tfsdk:"end_date"`
	Timezone    types.String             `tfsdk:"timezone"`
	Granularity types.String             `tfsdk:"granularity"`
	Metrics     []types.String           `tfsdk:"metrics"`
	Dimensions  []types.String           `tfsdk:"dimensions"`
	DomainID    []types.String           `tfsdk:"domain_id"`
	EmailID     []types.String           `tfsdk:"email_id"`
	BroadcastID []types.String           `tfsdk:"broadcast_id"`
	Totals      map[string]types.Float64 `tfsdk:"totals"`
	Data        []metricsRowModel        `tfsdk:"data"`
}

func quoted(names []string) string {
	out := ""
	for i, n := range names {
		if i > 0 {
			out += ", "
		}
		out += "`" + n + "`"
	}
	return out
}

func (d *metricsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email_metrics"
}

func (d *metricsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	ids := func(what string) schema.ListAttribute {
		return schema.ListAttribute{
			MarkdownDescription: fmt.Sprintf("Only count emails of these %s IDs, up to %d.", what, maxFilterIDs),
			ElementType:         types.StringType,
			Optional:            true,
			Validators: []validator.List{
				listvalidator.SizeBetween(1, maxFilterIDs),
				listvalidator.NoNullValues(),
				listvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
			},
		}
	}
	key := func(d string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: d, Computed: true}
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the account's email metrics (counts and rates of sent, delivered, opened, clicked, " +
			"bounced and other emails) over a period, optionally grouped by period, domain, email or broadcast. " +
			"The `email` dimension and `email_id` cannot be combined with the `broadcast` dimension or `broadcast_id`.",
		Attributes: map[string]schema.Attribute{
			"start_date": schema.StringAttribute{
				MarkdownDescription: "Start of the range, an ISO 8601 date or timestamp. The API defaults to 6 days before " +
					"`end_date`; when unset, holds the start the API used.",
				Optional: true,
				Computed: true,
			},
			"end_date": schema.StringAttribute{
				MarkdownDescription: "End of the range, an ISO 8601 date or timestamp. The API defaults to now; when unset, " +
					"holds the end the API used.",
				Optional: true,
				Computed: true,
			},
			"timezone": schema.StringAttribute{
				MarkdownDescription: "IANA time zone for dates and periods, for example `Europe/London`. The API defaults to `UTC`.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"granularity": schema.StringAttribute{
				MarkdownDescription: "The size of each period for the `period` dimension: one of " + quoted(granularities) +
					". The API defaults to `daily`; when unset, holds the granularity used.",
				Optional:   true,
				Computed:   true,
				Validators: []validator.String{stringvalidator.OneOf(granularities...)},
			},
			"metrics": schema.ListAttribute{
				MarkdownDescription: "The metrics to compute, from " + quoted(metricNames) + ". The API defaults to " +
					"all; when unset, holds the metrics computed.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators:  []validator.List{listvalidator.SizeAtLeast(1), listvalidator.ValueStringsAre(stringvalidator.OneOf(metricNames...))},
			},
			"dimensions": schema.ListAttribute{
				MarkdownDescription: "What to group `data` by, from " + quoted(dimensionNames) + ". Without " +
					"dimensions `data` is empty and only `totals` is set.",
				ElementType: types.StringType,
				Optional:    true,
				Computed:    true,
				Validators:  []validator.List{listvalidator.ValueStringsAre(stringvalidator.OneOf(dimensionNames...))},
			},
			"domain_id":    ids("sending domain"),
			"email_id":     ids("email"),
			"broadcast_id": ids("broadcast"),
			"totals": schema.MapAttribute{
				MarkdownDescription: "Each metric over the whole range, by name. Counts are whole numbers; rates are " +
					"fractions as the API returns them.",
				ElementType: types.Float64Type,
				Computed:    true,
			},
			"data": schema.ListNestedAttribute{
				MarkdownDescription: "One row per combination of the requested dimensions; empty without dimensions.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"period":         key("The start of the row's period, with the `period` dimension; null otherwise."),
					"domain_id":      key("The domain's ID, with the `domain` dimension; null otherwise."),
					"domain_name":    key("The domain's name, with the `domain` dimension; null otherwise."),
					"email_id":       key("The email's ID, with the `email` dimension; null otherwise."),
					"broadcast_id":   key("The broadcast's ID, with the `broadcast` dimension; null otherwise."),
					"broadcast_name": key("The broadcast's name, with the `broadcast` dimension; null otherwise."),
					"metrics": schema.MapAttribute{
						MarkdownDescription: "The row's metrics, by metric name.",
						ElementType:         types.Float64Type,
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *metricsDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{emailBroadcastConflict{}}
}

// emailBroadcastConflict rejects the email dimension or email_id together
// with the broadcast dimension or broadcast_id, which the API refuses.
type emailBroadcastConflict struct{}

func (emailBroadcastConflict) Description(context.Context) string {
	return "the email dimension and email_id cannot be combined with the broadcast dimension and broadcast_id"
}

func (v emailBroadcastConflict) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (emailBroadcastConflict) ValidateDataSource(ctx context.Context, req datasource.ValidateConfigRequest, resp *datasource.ValidateConfigResponse) {
	var dims, emailIDs, broadcastIDs types.List
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("dimensions"), &dims)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("email_id"), &emailIDs)...)
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("broadcast_id"), &broadcastIDs)...)
	if resp.Diagnostics.HasError() || dims.IsUnknown() {
		return
	}
	var names []types.String
	if !dims.IsNull() {
		resp.Diagnostics.Append(dims.ElementsAs(ctx, &names, false)...)
	}
	has := func(name string) bool {
		return slices.ContainsFunc(names, func(s types.String) bool { return s.ValueString() == name })
	}
	email := has(resend.MetricsDimensionEmail) || !emailIDs.IsNull()
	broadcast := has(resend.MetricsDimensionBroadcast) || !broadcastIDs.IsNull()
	if email && broadcast {
		resp.Diagnostics.AddError("Invalid Attribute Combination",
			"The email dimension and email_id cannot be combined with the broadcast dimension and broadcast_id.")
	}
}

func (d *metricsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func stringValues(l []types.String) []string {
	var out []string
	for _, s := range l {
		out = append(out, s.ValueString())
	}
	return out
}

func stringList(l []string) []types.String {
	out := []types.String{}
	for _, s := range l {
		out = append(out, types.StringValue(s))
	}
	return out
}

func (d *metricsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config metricsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	m, err := d.client.X.GetMetrics(ctx, resendx.MetricsQuery{
		StartDate:   config.StartDate.ValueString(),
		EndDate:     config.EndDate.ValueString(),
		Timezone:    config.Timezone.ValueString(),
		Granularity: config.Granularity.ValueString(),
		Metrics:     stringValues(config.Metrics),
		Dimensions:  stringValues(config.Dimensions),
		DomainID:    stringValues(config.DomainID),
		EmailID:     stringValues(config.EmailID),
		BroadcastID: stringValues(config.BroadcastID),
	})
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading email metrics", err)
		return
	}
	// Take the API's values only for unconfigured inputs: its echo is
	// normalised (dates as timestamps, metrics reordered) and would differ.
	state := config
	if config.StartDate.IsNull() {
		state.StartDate = types.StringValue(m.StartDate)
	}
	if config.EndDate.IsNull() {
		state.EndDate = types.StringValue(m.EndDate)
	}
	if config.Granularity.IsNull() {
		state.Granularity = types.StringValue(m.Granularity)
	}
	if config.Metrics == nil {
		state.Metrics = stringList(m.Metrics)
	}
	if config.Dimensions == nil {
		state.Dimensions = stringList(m.Dimensions)
	}
	state.Totals = map[string]types.Float64{}
	for k, v := range m.Totals {
		state.Totals[k] = types.Float64Value(v)
	}
	state.Data = []metricsRowModel{}
	for _, row := range m.Data {
		r := metricsRowModel{Metrics: map[string]types.Float64{}}
		str := func(k string) types.String {
			if s, ok := row[k].(string); ok {
				return types.StringValue(s)
			}
			return types.StringNull()
		}
		r.Period, r.DomainID, r.DomainName = str("period"), str("domain_id"), str("domain_name")
		r.EmailID, r.BroadcastID, r.BroadcastName = str("email_id"), str("broadcast_id"), str("broadcast_name")
		for k, v := range row {
			if f, ok := v.(float64); ok {
				r.Metrics[k] = types.Float64Value(f)
			}
		}
		state.Data = append(state.Data, r)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
