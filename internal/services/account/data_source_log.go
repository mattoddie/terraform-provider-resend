package account

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*logDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*logDataSource)(nil)
)

// NewLogDataSource returns the resend_log data source.
func NewLogDataSource() datasource.DataSource { return &logDataSource{} }

type logDataSource struct {
	client *clients.Clients
}

type logModel struct {
	ID             types.String `tfsdk:"id"`
	CreatedAt      types.String `tfsdk:"created_at"`
	Endpoint       types.String `tfsdk:"endpoint"`
	Method         types.String `tfsdk:"method"`
	ResponseStatus types.Int64  `tfsdk:"response_status"`
	UserAgent      types.String `tfsdk:"user_agent"`
}

type logDetailModel struct {
	logModel
	RequestBody  types.String `tfsdk:"request_body"`
	ResponseBody types.String `tfsdk:"response_body"`
}

// logAttributes are the attributes of a log entry, also in resend_logs.
func logAttributes() map[string]schema.Attribute {
	str := func(d string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: d, Computed: true}
	}
	return map[string]schema.Attribute{
		"id":         str("The ID of the log entry."),
		"created_at": str("When the request was made, as the API returns it."),
		"endpoint":   str("The API path that was called, for example `/emails`."),
		"method":     str("The HTTP method of the request, for example `POST`."),
		"response_status": schema.Int64Attribute{
			MarkdownDescription: "The HTTP status of the response.",
			Computed:            true,
		},
		"user_agent": str("The `User-Agent` of the client that made the request; null if it sent none."),
	}
}

func logValue(l resendx.Log) logModel {
	return logModel{
		ID:             types.StringValue(l.ID),
		CreatedAt:      types.StringValue(l.CreatedAt),
		Endpoint:       types.StringValue(l.Endpoint),
		Method:         types.StringValue(l.Method),
		ResponseStatus: types.Int64Value(l.ResponseStatus),
		UserAgent:      types.StringPointerValue(l.UserAgent),
	}
}

func (d *logDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_log"
}

func (d *logDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	attrs := logAttributes()
	attrs["id"] = schema.StringAttribute{
		MarkdownDescription: "The ID of the log entry to read.",
		Required:            true,
		Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
	}
	attrs["request_body"] = schema.StringAttribute{
		MarkdownDescription: "The request's JSON body; null if it had none. Request bodies can hold email " +
			"content and personal data. Sensitive, which hides it in plan output, but stored in state in plain " +
			"text: protect your state.",
		Computed:  true,
		Sensitive: true,
	}
	attrs["response_body"] = schema.StringAttribute{
		MarkdownDescription: "The response's JSON body; null if it had none. Responses can hold secrets such as " +
			"a new API key's token or a webhook's signing secret. Sensitive, which hides it in plan output, but " +
			"stored in state in plain text: protect your state.",
		Computed:  true,
		Sensitive: true,
	}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one entry of the account's API request log, including the request and " +
			"response bodies, which are stored in state in plain text and can hold secrets. Use `resend_logs` to " +
			"find entries.",
		Attributes: attrs,
	}
}

func (d *logDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *logDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var id types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		return
	}
	l, err := d.client.X.GetLog(ctx, id.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Log entry not found",
				fmt.Sprintf("No Resend log entry has the ID %q.", id.ValueString()))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading log entry", err)
		return
	}
	state := logDetailModel{logModel: logValue(l), RequestBody: rawJSON(l.RequestBody), ResponseBody: rawJSON(l.ResponseBody)}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// rawJSON returns a JSON body as a string; absent or null is null.
func rawJSON(raw []byte) types.String {
	if len(raw) == 0 || string(raw) == "null" {
		return types.StringNull()
	}
	return types.StringValue(string(raw))
}
