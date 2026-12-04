package account

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// defaultLogsLimit applies without a limit: the log grows with every API
// call, so it is never read in full.
const defaultLogsLimit = 100

// maxLogsLimit bounds limit.
const maxLogsLimit = 1000

var (
	_ datasource.DataSource              = (*logsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*logsDataSource)(nil)
)

// NewLogsDataSource returns the resend_logs data source.
func NewLogsDataSource() datasource.DataSource { return &logsDataSource{} }

type logsDataSource struct {
	client *clients.Clients
}

type logsModel struct {
	Limit types.Int64 `tfsdk:"limit"`
	Logs  []logModel  `tfsdk:"logs"`
}

func (d *logsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_logs"
}

func (d *logsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the newest entries of the account's API request log, without their bodies " +
			"(read one entry with `resend_log` for those).",
		Attributes: map[string]schema.Attribute{
			"limit": schema.Int64Attribute{
				MarkdownDescription: "How many entries to read, newest first, 1 to 1000. Defaults to 100.",
				Optional:            true,
				Validators:          []validator.Int64{int64validator.Between(1, maxLogsLimit)},
			},
			"logs": schema.ListNestedAttribute{
				MarkdownDescription: "The log entries, newest first.",
				Computed:            true,
				NestedObject:        schema.NestedAttributeObject{Attributes: logAttributes()},
			},
		},
	}
}

func (d *logsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *logsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config logsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit := defaultLogsLimit
	if !config.Limit.IsNull() {
		limit = int(config.Limit.ValueInt64())
	}
	logs, err := tfx.ListUpTo(ctx, limit, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.Log, bool, error) {
		return d.client.X.ListLogs(ctx, opts)
	}, func(l resendx.Log) string { return l.ID })
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing logs", err)
		return
	}
	config.Logs = []logModel{}
	for _, l := range logs {
		config.Logs = append(config.Logs, logValue(l))
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
