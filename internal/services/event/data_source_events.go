package event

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
	_ datasource.DataSource              = (*eventsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*eventsDataSource)(nil)
)

// NewEventsDataSource returns the resend_events data source.
func NewEventsDataSource() datasource.DataSource { return &eventsDataSource{} }

type eventsDataSource struct {
	client *clients.Clients
}

type eventsDataSourceModel struct {
	Events types.List `tfsdk:"events"`
}

var eventsItemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"name":       types.StringType,
	"schema":     types.MapType{ElemType: types.StringType},
	"created_at": types.StringType,
}

func (d *eventsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_events"
}

func (d *eventsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the event definitions in the Resend account, newest first.",
		Attributes: map[string]schema.Attribute{
			"events": schema.ListNestedAttribute{
				MarkdownDescription: "The events, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":   schema.StringAttribute{MarkdownDescription: "The ID of the event.", Computed: true},
					"name": schema.StringAttribute{MarkdownDescription: "The name of the event.", Computed: true},
					"schema": schema.MapAttribute{
						MarkdownDescription: "The event's payload properties and their types; null if it has no schema.",
						ElementType:         types.StringType,
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the event was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *eventsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *eventsDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	events, err := listEvents(ctx, d.client, 0)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing events", err)
		return
	}
	items := []eventModel{}
	for _, e := range events {
		items = append(items, eventModel{
			ID: types.StringValue(e.Id), Name: types.StringValue(e.Name), Schema: schemaValue(e.Schema),
			CreatedAt: types.StringValue(e.CreatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: eventsItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &eventsDataSourceModel{Events: list})...)
}
