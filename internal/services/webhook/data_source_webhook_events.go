package webhook

import (
	"context"
	"fmt"
	"net/url"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework-validators/int64validator"
	"github.com/hashicorp/terraform-plugin-framework-validators/listvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	// defaultEventsLimit applies without a limit: a webhook's events grow
	// with every email, so they are never read in full.
	defaultEventsLimit = 100
	// maxEventsLimit bounds limit.
	maxEventsLimit = 1000
)

// eventStatuses are the delivery statuses of a webhook event.
var eventStatuses = []string{
	resend.WebhookEventStatusPending, resend.WebhookEventStatusAttempting,
	resend.WebhookEventStatusSuccess, resend.WebhookEventStatusFailed,
}

const eventStatusDescription = "`pending` (waiting for a delivery attempt), `attempting` (being delivered or " +
	"retried), `success` or `failed` (Resend gave up)."

var (
	_ datasource.DataSource              = (*webhookEventsDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*webhookEventsDataSource)(nil)
)

// NewWebhookEventsDataSource returns the resend_webhook_events data source.
func NewWebhookEventsDataSource() datasource.DataSource { return &webhookEventsDataSource{} }

type webhookEventsDataSource struct {
	client *clients.Clients
}

type webhookEventsModel struct {
	WebhookID types.String            `tfsdk:"webhook_id"`
	Status    []types.String          `tfsdk:"status"`
	Limit     types.Int64             `tfsdk:"limit"`
	Events    []webhookEventItemModel `tfsdk:"events"`
}

type webhookEventItemModel struct {
	ID        types.String `tfsdk:"id"`
	Type      types.String `tfsdk:"type"`
	Status    types.String `tfsdk:"status"`
	CreatedAt types.String `tfsdk:"created_at"`
}

func (d *webhookEventsDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_events"
}

func (d *webhookEventsDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Lists the newest events Resend sent, or tried to send, to a webhook, with their " +
			"delivery status but not their payloads (read one with `resend_webhook_event`). Use it to find the " +
			"`event_id` of a failed delivery for the `resend_webhook_event_replay` action.",
		Attributes: map[string]schema.Attribute{
			"webhook_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the webhook whose events to list.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"status": schema.ListAttribute{
				MarkdownDescription: "Only list events with one of these statuses: `pending`, `attempting`, " +
					"`success` or `failed`. Omit to list all. The API cannot filter, so the provider filters the " +
					"events it read (see `limit`).",
				ElementType: types.StringType,
				Optional:    true,
				Validators: []validator.List{
					listvalidator.SizeAtLeast(1),
					listvalidator.ValueStringsAre(stringvalidator.OneOf(eventStatuses...)),
				},
			},
			"limit": schema.Int64Attribute{
				MarkdownDescription: "How many of the webhook's newest events to read, 1 to 1000, before " +
					"filtering by `status`. Defaults to 100.",
				Optional:   true,
				Validators: []validator.Int64{int64validator.Between(1, maxEventsLimit)},
			},
			"events": schema.ListNestedAttribute{
				MarkdownDescription: "The events, newest first.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{
						MarkdownDescription: "The ID of the event, for `resend_webhook_event` and the " +
							"`resend_webhook_event_replay` action's `event_id`.",
						Computed: true,
					},
					"type": schema.StringAttribute{
						MarkdownDescription: "The event type, such as `email.delivered`.",
						Computed:            true,
					},
					"status": schema.StringAttribute{
						MarkdownDescription: "The delivery status: " + eventStatusDescription,
						Computed:            true,
					},
					"created_at": schema.StringAttribute{
						MarkdownDescription: "When the event was created, as the API returns it.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *webhookEventsDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *webhookEventsDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config webhookEventsModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	limit := defaultEventsLimit
	if !config.Limit.IsNull() {
		limit = int(config.Limit.ValueInt64())
	}
	id := config.WebhookID.ValueString()
	events, err := tfx.ListUpTo(ctx, limit, func(ctx context.Context, opts *resend.ListOptions) ([]resend.WebhookEventLog, bool, error) {
		page, err := d.client.SDK.Webhooks.ListEventsWithOptions(ctx, url.PathEscape(id), &resend.ListWebhookEventsOptions{
			Limit: opts.Limit, After: opts.After,
		})
		if err != nil {
			return nil, false, err
		}
		return page.Data, page.HasMore, nil
	}, func(e resend.WebhookEventLog) string { return e.Id })
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("webhook_id"), "Webhook not found",
				fmt.Sprintf("No Resend webhook has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Listing webhook events", err)
		return
	}
	var statuses []string
	for _, s := range config.Status {
		statuses = append(statuses, s.ValueString())
	}
	config.Events = []webhookEventItemModel{}
	for _, e := range events {
		if statuses != nil && !slices.Contains(statuses, e.Status) {
			continue
		}
		config.Events = append(config.Events, webhookEventItemModel{
			ID:        types.StringValue(e.Id),
			Type:      types.StringValue(e.Type),
			Status:    types.StringValue(e.Status),
			CreatedAt: types.StringValue(e.CreatedAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
