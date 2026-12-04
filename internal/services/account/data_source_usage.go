package account

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*usageDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*usageDataSource)(nil)
)

// NewUsageDataSource returns the resend_usage data source.
func NewUsageDataSource() datasource.DataSource { return &usageDataSource{} }

type usageDataSource struct {
	client *clients.Clients
}

type usagePeriodModel struct {
	Used     types.Int64  `tfsdk:"used"`
	Limit    types.Int64  `tfsdk:"limit"`
	Sent     types.Int64  `tfsdk:"sent"`
	Received types.Int64  `tfsdk:"received"`
	ResetsAt types.String `tfsdk:"resets_at"`
}

type usageEmailsModel struct {
	Daily   usagePeriodModel `tfsdk:"daily"`
	Monthly usagePeriodModel `tfsdk:"monthly"`
}

type usageCountModel struct {
	Used  types.Int64 `tfsdk:"used"`
	Limit types.Int64 `tfsdk:"limit"`
}

type usageAICreditsModel struct {
	Used           types.Int64  `tfsdk:"used"`
	Limit          types.Int64  `tfsdk:"limit"`
	NextIncreaseAt types.String `tfsdk:"next_increase_at"`
}

type usageAutomationRunsModel struct {
	Used     types.Int64  `tfsdk:"used"`
	Limit    types.Int64  `tfsdk:"limit"`
	ResetsAt types.String `tfsdk:"resets_at"`
}

type usageRateLimitModel struct {
	Limit    types.Int64  `tfsdk:"limit"`
	Duration types.String `tfsdk:"duration"`
}

type usageModel struct {
	Emails         usageEmailsModel         `tfsdk:"emails"`
	Contacts       usageCountModel          `tfsdk:"contacts"`
	Segments       usageCountModel          `tfsdk:"segments"`
	Broadcasts     usageCountModel          `tfsdk:"broadcasts"`
	Domains        usageCountModel          `tfsdk:"domains"`
	AICredits      usageAICreditsModel      `tfsdk:"ai_credits"`
	AutomationRuns usageAutomationRunsModel `tfsdk:"automation_runs"`
	RateLimit      usageRateLimitModel      `tfsdk:"rate_limit"`
}

func intAttr(d string) schema.Int64Attribute {
	return schema.Int64Attribute{MarkdownDescription: d, Computed: true}
}

func strAttr(d string) schema.StringAttribute {
	return schema.StringAttribute{MarkdownDescription: d, Computed: true}
}

const unlimited = "; null means no limit"

func countAttr(what string, extra map[string]schema.Attribute) schema.SingleNestedAttribute {
	attrs := map[string]schema.Attribute{
		"used":  intAttr("How many " + what + " are in use."),
		"limit": intAttr("How many " + what + " the plan allows" + unlimited + "."),
	}
	for k, v := range extra {
		attrs[k] = v
	}
	return schema.SingleNestedAttribute{MarkdownDescription: "The " + what + " quota.", Computed: true, Attributes: attrs}
}

func periodAttr(period string) schema.SingleNestedAttribute {
	return schema.SingleNestedAttribute{
		MarkdownDescription: "The " + period + " email quota.",
		Computed:            true,
		Attributes: map[string]schema.Attribute{
			"used":      intAttr("How many emails count against the " + period + " quota so far."),
			"limit":     intAttr("The " + period + " email quota" + unlimited + "."),
			"sent":      intAttr("How many emails were sent in the period."),
			"received":  intAttr("How many emails were received in the period."),
			"resets_at": strAttr("When the period ends and the quota resets, as the API returns it."),
		},
	}
}

func (d *usageDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_usage"
}

func (d *usageDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads the account's usage and quotas: emails today and this month, contacts, segments, " +
			"broadcasts, domains, AI credits, automation runs and the API rate limit. Useful in `check` blocks, " +
			"for example to warn when the monthly quota is nearly used.",
		Attributes: map[string]schema.Attribute{
			"emails": schema.SingleNestedAttribute{
				MarkdownDescription: "The email quotas.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"daily":   periodAttr("daily"),
					"monthly": periodAttr("monthly"),
				},
			},
			"contacts":   countAttr("contacts", nil),
			"segments":   countAttr("segments", nil),
			"broadcasts": countAttr("broadcasts", nil),
			"domains":    countAttr("domains", nil),
			"ai_credits": countAttr("AI credits", map[string]schema.Attribute{
				"next_increase_at": strAttr("When more AI credits become available, as the API returns it; null if " +
					"not applicable."),
			}),
			"automation_runs": countAttr("automation runs", map[string]schema.Attribute{
				"resets_at": strAttr("When the automation run quota resets, as the API returns it."),
			}),
			"rate_limit": schema.SingleNestedAttribute{
				MarkdownDescription: "The API rate limit of the account.",
				Computed:            true,
				Attributes: map[string]schema.Attribute{
					"limit":    intAttr("How many requests are allowed per `duration`."),
					"duration": strAttr("The window the limit applies to, as the API returns it (for example `1s`)."),
				},
			},
		},
	}
}

func (d *usageDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *usageDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	u, err := d.client.X.GetUsage(ctx)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Reading usage", err)
		return
	}
	period := func(p resendx.UsagePeriod) usagePeriodModel {
		return usagePeriodModel{
			Used: types.Int64PointerValue(p.Used), Limit: types.Int64PointerValue(p.Limit),
			Sent: types.Int64PointerValue(p.Sent), Received: types.Int64PointerValue(p.Received),
			ResetsAt: types.StringPointerValue(p.ResetsAt),
		}
	}
	count := func(c resendx.UsageCount) usageCountModel {
		return usageCountModel{Used: types.Int64PointerValue(c.Used), Limit: types.Int64PointerValue(c.Limit)}
	}
	state := usageModel{
		Emails:     usageEmailsModel{Daily: period(u.Emails.Daily), Monthly: period(u.Emails.Monthly)},
		Contacts:   count(u.Contacts),
		Segments:   count(u.Segments),
		Broadcasts: count(u.Broadcasts),
		Domains:    count(u.Domains),
		AICredits: usageAICreditsModel{
			Used: types.Int64PointerValue(u.AICredits.Used), Limit: types.Int64PointerValue(u.AICredits.Limit),
			NextIncreaseAt: types.StringPointerValue(u.AICredits.NextIncreaseAt),
		},
		AutomationRuns: usageAutomationRunsModel{
			Used: types.Int64PointerValue(u.AutomationRuns.Used), Limit: types.Int64PointerValue(u.AutomationRuns.Limit),
			ResetsAt: types.StringPointerValue(u.AutomationRuns.ResetsAt),
		},
		RateLimit: usageRateLimitModel{
			Limit: types.Int64PointerValue(u.RateLimit.Limit), Duration: types.StringPointerValue(u.RateLimit.Duration),
		},
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
