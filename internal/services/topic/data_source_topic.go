package topic

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*topicDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*topicDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*topicDataSource)(nil)
)

// NewTopicDataSource returns the resend_topic data source.
func NewTopicDataSource() datasource.DataSource { return &topicDataSource{} }

type topicDataSource struct {
	client *clients.Clients
}

func (d *topicDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_topic"
}

func (d *topicDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a topic by `id` or `name` (exactly one). A name shared by several topics " +
			"is an error; use `id` then.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The topic's ID.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The topic's exact name.",
				Optional:            true,
				Computed:            true,
			},
			"description": schema.StringAttribute{MarkdownDescription: "The description of the topic; null if none.", Computed: true},
			"visibility": schema.StringAttribute{
				MarkdownDescription: "`private` or `public`; null if Resend does not return it.",
				Computed:            true,
			},
			"default_subscription": schema.StringAttribute{
				MarkdownDescription: "Whether new contacts are subscribed by default: `opt_in` or `opt_out`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the topic was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *topicDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *topicDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *topicDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config topicModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		topics, err := listTopics(ctx, d.client.X)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up topic", err)
			return
		}
		var matches []resendx.Topic
		for _, t := range topics {
			if t.Name == config.Name.ValueString() {
				matches = append(matches, t)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Topic not found",
				fmt.Sprintf("No Resend topic has the name %q.", config.Name.ValueString()))
			return
		case 1:
			id = matches[0].ID
		default:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous topic name",
				fmt.Sprintf("More than one Resend topic has the name %q (%d topics). Look the topic up by id instead.",
					config.Name.ValueString(), len(matches)))
			return
		}
	}

	// Get the topic so attributes come from one endpoint however it was found.
	t, err := d.client.X.GetTopic(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Topic not found",
				fmt.Sprintf("No Resend topic has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up topic", err)
		return
	}
	var state topicModel
	state.setFromAPI(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
