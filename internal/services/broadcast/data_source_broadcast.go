package broadcast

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
	_ datasource.DataSource                     = (*broadcastDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*broadcastDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*broadcastDataSource)(nil)
)

// NewBroadcastDataSource returns the resend_broadcast data source.
func NewBroadcastDataSource() datasource.DataSource { return &broadcastDataSource{} }

type broadcastDataSource struct {
	client *clients.Clients
}

func (d *broadcastDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast"
}

func (d *broadcastDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one broadcast, in any status, by ID or name; set exactly one of `id` " +
			"and `name`. A name shared by more than one broadcast is an error; use `id` then.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the broadcast to look up. Exactly one of `id` and `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the broadcast to look up (an exact match). Exactly one of `id` and " +
					"`name` must be set. Null when the broadcast has no name.",
				Optional: true,
				Computed: true,
			},
			"segment_id": schema.StringAttribute{MarkdownDescription: "The ID of the segment the broadcast is sent to.", Computed: true},
			"from":       schema.StringAttribute{MarkdownDescription: "The sender.", Computed: true},
			"subject":    schema.StringAttribute{MarkdownDescription: "The subject line.", Computed: true},
			"reply_to": schema.ListAttribute{
				MarkdownDescription: "The reply-to addresses; null if there are none.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"preview_text": schema.StringAttribute{MarkdownDescription: "The preview text; null if there is none.", Computed: true},
			"html":         schema.StringAttribute{MarkdownDescription: "The HTML body; null if there is none.", Computed: true},
			"text":         schema.StringAttribute{MarkdownDescription: "The plain-text body; null if there is none.", Computed: true},
			"topic_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the topic the broadcast is scoped to; null if it is not scoped to one.",
				Computed:            true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "The status of the broadcast: `draft`, or for example `queued` (scheduled) or `sent`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the broadcast was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *broadcastDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *broadcastDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *broadcastDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config broadcastModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		broadcasts, err := listBroadcasts(ctx, d.client.X, 0)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up broadcast", err)
			return
		}
		var matches []resendx.Broadcast
		for _, b := range broadcasts {
			if b.Name != nil && *b.Name == config.Name.ValueString() {
				matches = append(matches, b)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Broadcast not found",
				fmt.Sprintf("No Resend broadcast has the name %q.", config.Name.ValueString()))
			return
		case 1:
			id = matches[0].ID
		default:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous broadcast name",
				fmt.Sprintf("More than one Resend broadcast has the name %q (%d broadcasts). Look the broadcast up by id instead.",
					config.Name.ValueString(), len(matches)))
			return
		}
	}

	// Read the broadcast itself: list items carry no content.
	b, err := d.client.X.GetBroadcast(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Broadcast not found",
				fmt.Sprintf("No Resend broadcast has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up broadcast", err)
		return
	}
	state := broadcastModel{ReplyTo: types.ListNull(types.StringType)}
	state.setFromAPI(b)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
