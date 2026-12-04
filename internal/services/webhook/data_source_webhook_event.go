package webhook

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"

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

var (
	_ datasource.DataSource              = (*webhookEventDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*webhookEventDataSource)(nil)
)

// NewWebhookEventDataSource returns the resend_webhook_event data source.
func NewWebhookEventDataSource() datasource.DataSource { return &webhookEventDataSource{} }

type webhookEventDataSource struct {
	client *clients.Clients
}

type webhookEventModel struct {
	WebhookID     types.String          `tfsdk:"webhook_id"`
	ID            types.String          `tfsdk:"id"`
	Type          types.String          `tfsdk:"type"`
	Status        types.String          `tfsdk:"status"`
	CreatedAt     types.String          `tfsdk:"created_at"`
	NextAttemptAt types.String          `tfsdk:"next_attempt_at"`
	Payload       types.String          `tfsdk:"payload"`
	Attempts      []webhookAttemptModel `tfsdk:"attempts"`
}

type webhookAttemptModel struct {
	ID             types.String `tfsdk:"id"`
	HTTPStatusCode types.Int64  `tfsdk:"http_status_code"`
	Response       types.String `tfsdk:"response"`
	SentAt         types.String `tfsdk:"sent_at"`
}

func (d *webhookEventDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook_event"
}

func (d *webhookEventDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	nonEmpty := []validator.String{stringvalidator.LengthAtLeast(1)}
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads one event Resend sent, or tried to send, to a webhook: its delivery status, " +
			"payload and every delivery attempt with your endpoint's response. The payload and responses are " +
			"stored in state in plain text and can hold recipients' addresses and other personal data. Use " +
			"`resend_webhook_events` to find events.",
		Attributes: map[string]schema.Attribute{
			"webhook_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the webhook the event was sent to.",
				Required:            true,
				Validators:          nonEmpty,
			},
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the event, from `resend_webhook_events`.",
				Required:            true,
				Validators:          nonEmpty,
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
			"next_attempt_at": schema.StringAttribute{
				MarkdownDescription: "When Resend will next try to deliver the event, as the API returns it; null " +
					"once the status is `success` or `failed`.",
				Computed: true,
			},
			"payload": schema.StringAttribute{
				MarkdownDescription: "The event's payload, such as `{\"type\":\"email.sent\",...}`, as Resend " +
					"returns it re-encoded as JSON: decode it with `jsondecode`. It is not byte-for-byte the body " +
					"delivered to the endpoint (key order and spacing can differ), so it cannot be used to check " +
					"a webhook signature. Payloads hold recipients' addresses, subjects and other personal " +
					"data. Sensitive, which hides it in plan output, but stored in state in plain text: protect " +
					"your state.",
				Computed:  true,
				Sensitive: true,
			},
			"attempts": schema.ListNestedAttribute{
				MarkdownDescription: "The delivery attempts, newest first; empty before the first attempt.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"id": schema.StringAttribute{MarkdownDescription: "The ID of the attempt.", Computed: true},
					"http_status_code": schema.Int64Attribute{
						MarkdownDescription: "The HTTP status code the endpoint returned.",
						Computed:            true,
					},
					"response": schema.StringAttribute{
						MarkdownDescription: "The response body the endpoint returned. Sensitive, as an endpoint " +
							"can echo the payload or return error details; stored in state in plain text.",
						Computed:  true,
						Sensitive: true,
					},
					"sent_at": schema.StringAttribute{
						MarkdownDescription: "When the attempt was sent, as the API returns it.",
						Computed:            true,
					},
				}},
			},
		},
	}
}

func (d *webhookEventDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *webhookEventDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config webhookEventModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	webhookID, eventID := url.PathEscape(config.WebhookID.ValueString()), url.PathEscape(config.ID.ValueString())
	e, err := d.client.SDK.Webhooks.GetEventWithContext(ctx, webhookID, eventID)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Webhook event not found",
				fmt.Sprintf("Resend webhook %q has no event with the ID %q, or the webhook does not exist.",
					config.WebhookID.ValueString(), config.ID.ValueString()))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading webhook event", err)
		return
	}
	attempts, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.WebhookEventAttempt, bool, error) {
		page, err := d.client.SDK.Webhooks.ListEventAttemptsWithOptions(ctx, webhookID, eventID, &resend.ListWebhookEventAttemptsOptions{
			Limit: opts.Limit, After: opts.After,
		})
		if err != nil {
			return nil, false, err
		}
		return page.Data, page.HasMore, nil
	}, func(a resend.WebhookEventAttempt) string { return a.Id })
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing webhook event attempts", err)
		return
	}

	config.Type = types.StringValue(e.Type)
	config.Status = types.StringValue(e.Status)
	config.CreatedAt = types.StringValue(e.CreatedAt)
	config.NextAttemptAt = types.StringPointerValue(e.NextAttemptAt)
	config.Payload = types.StringNull()
	if e.Payload != nil {
		b, err := json.Marshal(e.Payload)
		if err != nil {
			resp.Diagnostics.AddError("Reading webhook event", "Encoding the payload: "+err.Error())
			return
		}
		config.Payload = types.StringValue(string(b))
	}
	config.Attempts = []webhookAttemptModel{}
	for _, a := range attempts {
		config.Attempts = append(config.Attempts, webhookAttemptModel{
			ID:             types.StringValue(a.Id),
			HTTPStatusCode: types.Int64Value(int64(a.HttpStatusCode)),
			Response:       types.StringValue(a.Response),
			SentAt:         types.StringValue(a.SentAt),
		})
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &config)...)
}
