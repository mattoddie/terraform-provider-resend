package inbox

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
	_ datasource.DataSource                     = (*inboxDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*inboxDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*inboxDataSource)(nil)
)

// NewInboxDataSource returns the resend_inbox data source.
func NewInboxDataSource() datasource.DataSource { return &inboxDataSource{} }

type inboxDataSource struct {
	client *clients.Clients
}

type inboxDataSourceModel struct {
	inboxModel
	Unread       types.Int64  `tfsdk:"unread"`
	Drafts       types.Int64  `tfsdk:"drafts"`
	LastReceived types.String `tfsdk:"last_received"`
	UpdatedAt    types.String `tfsdk:"updated_at"`
}

func (d *inboxDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox"
}

func (d *inboxDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an inbox by `id` or `email_address` (exactly one); errors if none matches.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The inbox's ID.",
				Optional:            true,
				Computed:            true,
			},
			"email_address": schema.StringAttribute{
				MarkdownDescription: "The inbox's address; case-insensitive.",
				Optional:            true,
				Computed:            true,
				CustomType:          tfx.LowercaseEqualType{},
			},
			"name":              schema.StringAttribute{MarkdownDescription: "The internal name of the inbox.", Computed: true},
			"from_name":         schema.StringAttribute{MarkdownDescription: "The sender name recipients see; null when unset.", Computed: true},
			"forwarding":        schema.BoolAttribute{MarkdownDescription: "Whether the inbox has a receiving address to forward mail to.", Computed: true},
			"receiving_address": schema.StringAttribute{MarkdownDescription: "The forwarding address; null unless forwarding is enabled.", Computed: true},
			"domain_id":         schema.StringAttribute{MarkdownDescription: "The ID of the domain the inbox's address is on.", Computed: true},
			"unread":            schema.Int64Attribute{MarkdownDescription: "Unread threads at read time.", Computed: true},
			"drafts":            schema.Int64Attribute{MarkdownDescription: "Drafts at read time.", Computed: true},
			"last_received":     schema.StringAttribute{MarkdownDescription: "When the inbox last received mail, as the API returns it; null if never.", Computed: true},
			"created_at":        schema.StringAttribute{MarkdownDescription: "When the inbox was created, as the API returns it.", Computed: true},
			"updated_at":        schema.StringAttribute{MarkdownDescription: "When the inbox was last updated, as the API returns it.", Computed: true},
		},
	}
}

func (d *inboxDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("email_address")),
	}
}

func (d *inboxDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *inboxDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config inboxDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API takes an ID or an address in the same place.
	key, attr, what := config.ID.ValueString(), "id", "ID"
	if config.ID.IsNull() {
		key, attr, what = config.EmailAddress.ValueString(), "email_address", "email address"
	}
	in, err := d.client.SDK.Inboxes.GetWithContext(ctx, key)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Inbox not found",
				fmt.Sprintf("No Resend inbox has the %s %q.", what, key))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up inbox", err)
		return
	}
	state := inboxDataSourceModel{inboxModel: newInboxModel()}
	state.EmailAddress = config.EmailAddress
	state.setFromGet(in)
	state.Unread = types.Int64Value(int64(in.Unread))
	state.Drafts = types.Int64Value(int64(in.Drafts))
	state.LastReceived = types.StringPointerValue(in.LastReceived)
	state.UpdatedAt = types.StringValue(in.UpdatedAt)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
