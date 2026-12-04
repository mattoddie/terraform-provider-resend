package suppression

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
	_ datasource.DataSource                     = (*suppressionDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*suppressionDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*suppressionDataSource)(nil)
)

// NewSuppressionDataSource returns the resend_suppression data source.
func NewSuppressionDataSource() datasource.DataSource { return &suppressionDataSource{} }

type suppressionDataSource struct {
	client *clients.Clients
}

func (d *suppressionDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppression"
}

func (d *suppressionDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a suppression by `id` or `email` (exactly one); errors if the address is " +
			"not suppressed.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The suppression's ID.",
				Optional:            true,
				Computed:            true,
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "The suppressed address; case-insensitive.",
				Optional:            true,
				Computed:            true,
				CustomType:          tfx.LowercaseEqualType{},
			},
			"origin": schema.StringAttribute{
				MarkdownDescription: "Why the address is suppressed: `manual`, `bounce` or `complaint`.",
				Computed:            true,
			},
			"source_id": schema.StringAttribute{
				MarkdownDescription: "The event that caused it, such as the bounced email; null for `manual`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the suppression was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *suppressionDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("email")),
	}
}

func (d *suppressionDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *suppressionDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config suppressionModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API takes an ID or an email in the same place.
	key, attr, what := config.ID.ValueString(), "id", "ID"
	if config.ID.IsNull() {
		key, attr, what = config.Email.ValueString(), "email", "email address"
	}
	s, err := d.client.SDK.Suppressions.GetWithContext(ctx, key)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Suppression not found",
				fmt.Sprintf("No Resend suppression has the %s %q.", what, key))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up suppression", err)
		return
	}
	state := newModel()
	state.Email = config.Email
	state.setFromGet(s)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
