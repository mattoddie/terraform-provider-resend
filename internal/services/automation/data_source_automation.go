package automation

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*automationDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*automationDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*automationDataSource)(nil)
)

// NewAutomationDataSource returns the resend_automation data source.
func NewAutomationDataSource() datasource.DataSource { return &automationDataSource{} }

type automationDataSource struct {
	client *clients.Clients
}

func (d *automationDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation"
}

func (d *automationDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one automation, with its steps and connections, by ID or name; set " +
			"exactly one of `id` and `name`. A name shared by more than one automation is an error; use `id` " +
			"then.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the automation to look up. Exactly one of `id` and `name` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"name": schema.StringAttribute{
				MarkdownDescription: "The name of the automation to look up (an exact match). Exactly one of `id` " +
					"and `name` must be set.",
				Optional: true,
				Computed: true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the automation is enabled (Resend's status `enabled`).",
				Computed:            true,
			},
			"steps": schema.StringAttribute{
				MarkdownDescription: "The automation's steps as compact JSON: an array of objects with `key`, " +
					"`type` and `config`.",
				Computed:   true,
				CustomType: jsontypes.NormalizedType{},
			},
			"connections": schema.StringAttribute{
				MarkdownDescription: "The automation's connections as compact JSON: an array of objects with " +
					"`from`, `to` and, unless it is `default`, `type`.",
				Computed:   true,
				CustomType: jsontypes.NormalizedType{},
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the automation was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *automationDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("name")),
	}
}

func (d *automationDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *automationDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config automationModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	id := config.ID.ValueString()
	if config.ID.IsNull() {
		automations, err := listAutomations(ctx, d.client, "", 0)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up automation", err)
			return
		}
		var matches []string
		for _, a := range automations {
			if a.Name == config.Name.ValueString() {
				matches = append(matches, a.Id)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Automation not found",
				fmt.Sprintf("No Resend automation has the name %q.", config.Name.ValueString()))
			return
		case 1:
			id = matches[0]
		default:
			resp.Diagnostics.AddAttributeError(path.Root("name"), "Ambiguous automation name",
				fmt.Sprintf("More than one Resend automation has the name %q (%d automations). Look the automation up by id instead.",
					config.Name.ValueString(), len(matches)))
			return
		}
	}

	// Read the automation itself: list items carry no steps.
	a, err := d.client.X.GetAutomation(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Automation not found",
				fmt.Sprintf("No Resend automation has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up automation", err)
		return
	}
	state := automationModel{Steps: jsontypes.NewNormalizedNull(), Connections: jsontypes.NewNormalizedNull()}
	state.setFromAPI(a, &resp.Diagnostics)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
