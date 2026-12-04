package broadcast

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*broadcastsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*broadcastsDataSource)(nil)
)

// NewBroadcastsDataSource returns the resend_broadcasts data source.
func NewBroadcastsDataSource() datasource.DataSource { return &broadcastsDataSource{} }

type broadcastsDataSource struct {
	client *clients.Clients
}

type broadcastsDataSourceModel struct {
	Broadcasts types.List `tfsdk:"broadcasts"`
}

type broadcastsItem struct {
	ID          types.String `tfsdk:"id"`
	Name        types.String `tfsdk:"name"`
	SegmentID   types.String `tfsdk:"segment_id"`
	Status      types.String `tfsdk:"status"`
	CreatedAt   types.String `tfsdk:"created_at"`
	ScheduledAt types.String `tfsdk:"scheduled_at"`
	SentAt      types.String `tfsdk:"sent_at"`
}

var broadcastsItemAttrTypes = map[string]attr.Type{
	"id":           types.StringType,
	"name":         types.StringType,
	"segment_id":   types.StringType,
	"status":       types.StringType,
	"created_at":   types.StringType,
	"scheduled_at": types.StringType,
	"sent_at":      types.StringType,
}

func (d *broadcastsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcasts"
}

func (d *broadcastsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the account's broadcasts, in any status, newest first. The list has no " +
			"content (subject, sender, HTML); use the `resend_broadcast` data source for that.",
		Attributes: map[string]schema.Attribute{
			"broadcasts": schema.ListNestedAttribute{
				MarkdownDescription: "The broadcasts, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":         schema.StringAttribute{MarkdownDescription: "The ID of the broadcast.", Computed: true},
					"name":       schema.StringAttribute{MarkdownDescription: "The name of the broadcast; null if it has none.", Computed: true},
					"segment_id": schema.StringAttribute{MarkdownDescription: "The ID of the segment the broadcast is sent to.", Computed: true},
					"status": schema.StringAttribute{
						MarkdownDescription: "The status: `draft`, or for example `queued` (scheduled) or `sent`.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the broadcast was created, as the API returns it.", Computed: true},
					"scheduled_at": schema.StringAttribute{
						MarkdownDescription: "When the broadcast is scheduled to be sent, as the API returns it; null if it is not scheduled.",
						Computed:            true,
					},
					"sent_at": schema.StringAttribute{
						MarkdownDescription: "When the broadcast was sent, as the API returns it; null if it has not been sent.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *broadcastsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *broadcastsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	broadcasts, err := listBroadcasts(ctx, d.client.X, 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing broadcasts", err)
		return
	}
	items := []broadcastsItem{}
	for _, b := range broadcasts {
		items = append(items, broadcastsItem{
			ID: types.StringValue(b.ID), Name: types.StringPointerValue(b.Name), SegmentID: types.StringValue(b.SegmentID),
			Status: types.StringValue(b.Status), CreatedAt: types.StringValue(b.CreatedAt),
			ScheduledAt: types.StringPointerValue(b.ScheduledAt), SentAt: types.StringPointerValue(b.SentAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: broadcastsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &broadcastsDataSourceModel{Broadcasts: list})...)
}
