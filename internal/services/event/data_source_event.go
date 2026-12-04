package event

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
	_ datasource.DataSource                     = (*eventDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*eventDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*eventDataSource)(nil)
)

// NewEventDataSource returns the resend_event data source.
func NewEventDataSource() datasource.DataSource { return &eventDataSource{} }

type eventDataSource struct {
	client *clients.Clients
}

func (d *eventDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event"
}

func (d *eventDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an event definition by `id` or `name` (exactly one).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The event's ID.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The event's name, for example `user.created`.",
				Optional:            true,
				Computed:            true,
			},
			"schema": schema.MapAttribute{
				MarkdownDescription: "Payload property types (`string`, `number`, `boolean` or `date`); null if no " +
					"schema.",
				ElementType: types.StringType,
				Computed:    true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the event was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *eventDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *eventDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *eventDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config eventModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	key, attr, what := config.ID.ValueString(), "id", "ID"
	if config.ID.IsNull() {
		key, attr, what = config.Name.ValueString(), "name", "name"
	}
	e, err := d.client.X.GetEvent(ctx, key)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Event not found",
				fmt.Sprintf("No Resend event has the %s %q.", what, key))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up event", err)
		return
	}
	// GetEvent matches ID or name; reject a match on the other one.
	if (attr == "id" && e.Id != key) || (attr == "name" && e.Name != key) {
		resp.Diagnostics.AddAttributeError(path.Root(attr), "Event not found",
			fmt.Sprintf("No Resend event has the %s %q.", what, key))
		return
	}
	var state eventModel
	state.setFromAPI(e)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
