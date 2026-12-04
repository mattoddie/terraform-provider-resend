package webhook

import (
	"context"
	"fmt"
	"net/url"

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
	_ datasource.DataSource                     = (*webhookDataSource)(nil)
	_ datasource.DataSourceWithConfigure        = (*webhookDataSource)(nil)
	_ datasource.DataSourceWithConfigValidators = (*webhookDataSource)(nil)
)

// NewWebhookDataSource returns the resend_webhook data source.
func NewWebhookDataSource() datasource.DataSource { return &webhookDataSource{} }

type webhookDataSource struct {
	client *clients.Clients
}

type webhookDataSourceModel struct {
	ID        types.String `tfsdk:"id"`
	Endpoint  types.String `tfsdk:"endpoint"`
	Events    types.Set    `tfsdk:"events"`
	Enabled   types.Bool   `tfsdk:"enabled"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (d *webhookDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (d *webhookDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a webhook by `id` or `endpoint` (exactly one). It leaves out the signing " +
			"secret, so the secret is not stored in this data source's state; the `resend_webhook` " +
			"resource has it.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The webhook's ID.",
				Optional:            true,
				Computed:            true,
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "The webhook's endpoint URL, matched exactly (case and trailing slash count). An " +
					"endpoint shared by several webhooks is an error; use `id` then.",
				Optional: true,
				Computed: true,
			},
			"events": schema.SetAttribute{
				MarkdownDescription: "The events the webhook receives.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"enabled": schema.BoolAttribute{
				MarkdownDescription: "Whether the webhook's status is `enabled`.",
				Computed:            true,
			},
			"created_at": schema.StringAttribute{
				MarkdownDescription: "When the webhook was created, as the API returns it.",
				Computed:            true,
			},
		},
	}
}

func (d *webhookDataSource) ConfigValidators(context.Context) []datasource.ConfigValidator {
	return []datasource.ConfigValidator{
		datasourcevalidator.ExactlyOneOf(path.MatchRoot("id"), path.MatchRoot("endpoint")),
	}
}

func (d *webhookDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *webhookDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config webhookDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}

	var h hook
	if !config.ID.IsNull() {
		w, err := d.client.SDK.Webhooks.GetWithContext(ctx, url.PathEscape(config.ID.ValueString()))
		if err != nil {
			if resendx.IsNotFound(err) {
				resp.Diagnostics.AddAttributeError(path.Root("id"), "Webhook not found",
					fmt.Sprintf("No Resend webhook has the ID %q.", config.ID.ValueString()))
				return
			}
			tfx.AddError(&resp.Diagnostics, "Looking up webhook", err)
			return
		}
		h = hookFromWebhook(w)
	} else {
		hooks, err := listWebhooks(ctx, d.client.SDK)
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Looking up webhook", err)
			return
		}
		matches := hooks[:0:0]
		for _, w := range hooks {
			if w.Endpoint == config.Endpoint.ValueString() {
				matches = append(matches, w)
			}
		}
		switch len(matches) {
		case 0:
			resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Webhook not found",
				fmt.Sprintf("No Resend webhook has the endpoint %q.", config.Endpoint.ValueString()))
			return
		case 1:
			h = hookFromList(matches[0])
		default:
			resp.Diagnostics.AddAttributeError(path.Root("endpoint"), "Ambiguous webhook endpoint",
				fmt.Sprintf("More than one Resend webhook has the endpoint %q (%d webhooks). Look the webhook up by id instead.",
					config.Endpoint.ValueString(), len(matches)))
			return
		}
	}
	state := webhookDataSourceModel{
		ID:        types.StringValue(h.ID),
		Endpoint:  types.StringValue(h.Endpoint),
		Events:    eventsSet(h.Events),
		Enabled:   h.enabled(&resp.Diagnostics),
		CreatedAt: types.StringValue(h.CreatedAt),
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
