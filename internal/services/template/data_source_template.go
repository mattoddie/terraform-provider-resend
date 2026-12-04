package template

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
	_ datasource.DataSource                     = (*templateDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*templateDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*templateDataSource)(nil)
)

// NewTemplateDataSource returns the resend_template data source.
func NewTemplateDataSource() datasource.DataSource { return &templateDataSource{} }

type templateDataSource struct {
	client *clients.Clients
}

// templateDataSourceModel is resend_template's model without publish.
type templateDataSourceModel = templateFields

func (d *templateDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template"
}

func (d *templateDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a template by `id` or `alias` (exactly one), with its latest saved content " +
			"(the draft if there are unpublished changes).",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The template's ID.",
				Optional:            true,
				Computed:            true,
			},
			"alias": schema.StringAttribute{
				MarkdownDescription: "The template's alias.",
				Optional:            true,
				Computed:            true,
			},
			"name":    schema.StringAttribute{MarkdownDescription: "The name of the template.", Computed: true},
			"from":    schema.StringAttribute{MarkdownDescription: "The default sender; null if none.", Computed: true},
			"subject": schema.StringAttribute{MarkdownDescription: "The default subject line; null if none.", Computed: true},
			"reply_to": schema.ListAttribute{
				MarkdownDescription: "The default reply-to addresses; null if none.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"html": schema.StringAttribute{MarkdownDescription: "The HTML body of the template.", Computed: true},
			"text": schema.StringAttribute{MarkdownDescription: "The plain-text body of the template.", Computed: true},
			"variables": schema.DynamicAttribute{
				MarkdownDescription: "The declared variables: a tuple of objects with `key`, `type` (`string`, `number`, " +
					"`boolean`, `object` or `list`) and any `fallback_value`.",
				Computed: true,
			},
			"status": schema.StringAttribute{
				MarkdownDescription: "`draft` until first published, then `published`.",
				Computed:            true,
			},
			"current_version_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the template's current version.",
				Computed:            true,
			},
			"published_at": schema.StringAttribute{
				MarkdownDescription: "When the template was last published, as the API returns it; null if never.",
				Computed:            true,
			},
			"has_unpublished_versions": schema.BoolAttribute{
				MarkdownDescription: "Whether there are unpublished changes.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the template was created, as the API returns it.", Computed: true},
			"updated_at": schema.StringAttribute{MarkdownDescription: "When the template was last changed, as the API returns it.", Computed: true},
		},
	}
}

func (d *templateDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("alias")),
	}
}

func (d *templateDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *templateDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config templateDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	attrName, key := "id", config.ID
	if config.ID.IsNull() {
		attrName, key = "alias", config.Alias
	}
	t, err := d.client.X.GetTemplate(ctx, key.ValueString())
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root(attrName), "Template not found",
				fmt.Sprintf("No Resend template has the %s %q.", attrName, key.ValueString()))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up template", err)
		return
	}
	state := templateFieldsFromAPI(t)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
