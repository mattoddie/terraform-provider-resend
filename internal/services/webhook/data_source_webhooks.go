package webhook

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
	_ datasource.DataSource              = (*webhooksDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*webhooksDataSource)(nil)
)

// NewWebhooksDataSource returns the resend_webhooks data source.
func NewWebhooksDataSource() datasource.DataSource { return &webhooksDataSource{} }

type webhooksDataSource struct {
	client *clients.Clients
}

type webhooksDataSourceModel struct {
	Webhooks types.List `tfsdk:"webhooks"`
}

type webhooksItemModel struct {
	ID        types.String `tfsdk:"id"`
	Endpoint  types.String `tfsdk:"endpoint"`
	Events    types.Set    `tfsdk:"events"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	CreatedAt types.String `tfsdk:"created_at"`
}

var webhooksItemAttrTypes = map[string]attr.Type{
	"id":         types.StringType,
	"endpoint":   types.StringType,
	"events":     types.SetType{ElemType: types.StringType},
	"enabled":    types.BoolType,
	"created_at": types.StringType,
}

func (d *webhooksDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhooks"
}

func (d *webhooksDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the webhooks, newest first, without signing secrets (Resend's list leaves them " +
			"out; the ephemeral `resend_webhook` reads one without storing it).",
		Attributes: map[string]schema.Attribute{
			"webhooks": schema.ListNestedAttribute{
				MarkdownDescription: "The webhooks, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id":       schema.StringAttribute{MarkdownDescription: "The ID of the webhook.", Computed: true},
					"endpoint": schema.StringAttribute{MarkdownDescription: "The URL Resend sends events to.", Computed: true},
					"events": schema.SetAttribute{
						MarkdownDescription: "The events the webhook receives.",
						ElementType:         types.StringType,
						Computed:            true,
					},
					"enabled": schema.BoolAttribute{
						MarkdownDescription: "Whether the webhook's status is `enabled`.",
						Computed:            true,
					},
					"created_at": schema.StringAttribute{MarkdownDescription: "When the webhook was created, as the API returns it.", Computed: true},
				}},
			},
		},
	}
}

func (d *webhooksDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *webhooksDataSource) Read(ctx context.Context, _ datasource.ReadRequest, resp *datasource.ReadResponse) {
	hooks, err := listWebhooks(ctx, d.client.SDK)
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing webhooks", err)
		return
	}
	items := []webhooksItemModel{}
	for _, w := range hooks {
		h := hookFromList(w)
		items = append(items, webhooksItemModel{
			ID:        types.StringValue(h.ID),
			Endpoint:  types.StringValue(h.Endpoint),
			Events:    eventsSet(h.Events),
			Enabled:   h.enabled(&resp.Diagnostics),
			CreatedAt: types.StringValue(h.CreatedAt),
		})
	}
	list, diags := types.ListValueFrom(ctx, types.ObjectType{AttrTypes: webhooksItemAttrTypes}, items)
	resp.Diagnostics.Append(diags...)
	resp.Diagnostics.Append(resp.State.Set(ctx, &webhooksDataSourceModel{Webhooks: list})...)
}
