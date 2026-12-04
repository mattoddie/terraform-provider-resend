package contact

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/datasourcevalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource                     = (*contactDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*contactDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*contactDataSource)(nil)
)

// NewContactDataSource returns the resend_contact data source.
func NewContactDataSource() datasource.DataSource { return &contactDataSource{} }

type contactDataSource struct {
	client *clients.Clients
}

func (d *contactDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact"
}

func (d *contactDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up one contact by ID or email; set exactly one of `id` and `email`.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact to look up. Exactly one of `id` and `email` must be set.",
				Optional:            true,
				Computed:            true,
			},
			"email": schema.StringAttribute{
				MarkdownDescription: "The email of the contact to look up, in any case. Exactly one of `id` " +
					"and `email` must be set. Kept as written when set; otherwise read as Resend stores it, " +
					"lower-cased.",
				Optional:   true,
				Computed:   true,
				CustomType: tfx.LowercaseEqualType{},
			},
			"first_name":   schema.StringAttribute{MarkdownDescription: "The contact's first name; null if none.", Computed: true},
			"last_name":    schema.StringAttribute{MarkdownDescription: "The contact's last name; null if none.", Computed: true},
			"unsubscribed": schema.BoolAttribute{MarkdownDescription: "Whether the contact is unsubscribed from all broadcasts.", Computed: true},
			"properties": schema.DynamicAttribute{
				MarkdownDescription: "The contact's custom properties, from key to value (a string or " +
					"number, by the property's type); null if none.",
				Computed: true,
			},
			"created_at": schema.StringAttribute{MarkdownDescription: "When the contact was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *contactDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("email")),
	}
}

func (d *contactDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *contactDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config contactModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	// The API takes an ID or an email in the same place.
	key, attr, what := config.ID.ValueString(), "id", "ID"
	if config.ID.IsNull() {
		key, attr, what = config.Email.ValueString(), "email", "email"
	}
	c, err := d.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(key)})
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root(attr), "Contact not found",
				fmt.Sprintf("No Resend contact has the %s %q.", what, key))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Looking up contact", err)
		return
	}
	state := contactModel{Email: tfx.NewLowercaseEqualNull(), Properties: types.DynamicNull()}
	state.setFromAPI(c, true)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
