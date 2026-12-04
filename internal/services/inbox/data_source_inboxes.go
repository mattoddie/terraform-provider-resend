package inbox

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*inboxesDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*inboxesDataSource)(nil)
)

// NewInboxesDataSource returns the resend_inboxes data source.
func NewInboxesDataSource() datasource.DataSource { return &inboxesDataSource{} }

type inboxesDataSource struct {
	client *clients.Clients
}

type inboxesDataSourceModel struct {
	Inboxes types.List `tfsdk:"inboxes"`
}

// inboxItem is a list item: unlike a get, no forwarding, receiving address or domain.
type inboxItem struct {
	ID           types.String            `tfsdk:"id"`
	EmailAddress tfx.LowercaseEqualValue `tfsdk:"email_address"`
	Name         types.String            `tfsdk:"name"`
	FromName     types.String            `tfsdk:"from_name"`
	Unread       types.Int64             `tfsdk:"unread"`
	LastReceived types.String            `tfsdk:"last_received"`
	CreatedAt    types.String            `tfsdk:"created_at"`
	UpdatedAt    types.String            `tfsdk:"updated_at"`
}

func newInboxItem(i resend.InboxListItem) inboxItem {
	return inboxItem{
		ID:           types.StringValue(i.Id),
		EmailAddress: tfx.NewLowercaseEqualValue(i.EmailAddress),
		Name:         types.StringPointerValue(i.Name),
		FromName:     optionalText(types.StringNull(), i.FromName),
		Unread:       types.Int64Value(int64(i.Unread)),
		LastReceived: types.StringPointerValue(i.LastReceived),
		CreatedAt:    types.StringValue(i.CreatedAt),
		UpdatedAt:    types.StringValue(i.UpdatedAt),
	}
}

var inboxItemAttrTypes = map[string]attr.Type{
	"id":            types.StringType,
	"email_address": tfx.LowercaseEqualType{},
	"name":          types.StringType,
	"from_name":     types.StringType,
	"unread":        types.Int64Type,
	"last_received": types.StringType,
	"created_at":    types.StringType,
	"updated_at":    types.StringType,
}

func (d *inboxesDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inboxes"
}

func (d *inboxesDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the inboxes, newest first, without forwarding, receiving address or domain; " +
			"use `resend_inbox` for those.",
		Attributes: map[string]schema.Attribute{
			"inboxes": schema.ListNestedAttribute{
				MarkdownDescription: "The inboxes, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":            schema.StringAttribute{MarkdownDescription: "The ID of the inbox.", Computed: true},
					"email_address": schema.StringAttribute{MarkdownDescription: "The address of the inbox, lower-cased.", Computed: true, CustomType: tfx.LowercaseEqualType{}},
					"name":          schema.StringAttribute{MarkdownDescription: "The internal name of the inbox.", Computed: true},
					"from_name":     schema.StringAttribute{MarkdownDescription: "The sender name recipients see; null when unset.", Computed: true},
					"unread":        schema.Int64Attribute{MarkdownDescription: "The number of unread threads in the inbox.", Computed: true},
					"last_received": schema.StringAttribute{MarkdownDescription: "When the inbox last received mail, as the API returns it; null if never.", Computed: true},
					"created_at":    schema.StringAttribute{MarkdownDescription: "When the inbox was created, as the API returns it.", Computed: true},
					"updated_at":    schema.StringAttribute{MarkdownDescription: "When the inbox was last updated, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *inboxesDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *inboxesDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	found, err := listInboxes(ctx, d.client.SDK, 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing inboxes", err)
		return
	}
	items := []inboxItem{}
	for _, i := range found {
		items = append(items, newInboxItem(i))
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: inboxItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &inboxesDataSourceModel{Inboxes: list})...)
}
