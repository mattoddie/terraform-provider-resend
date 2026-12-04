package webhook

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral"
	"github.com/hashicorp/terraform-plugin-framework/ephemeral/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ ephemeral.EphemeralResource              = (*webhookEphemeral)(nil)
	_ ephemeral.EphemeralResourceWithConfigure = (*webhookEphemeral)(nil)
)

// NewWebhookEphemeralResource returns the resend_webhook ephemeral resource.
func NewWebhookEphemeralResource() ephemeral.EphemeralResource { return &webhookEphemeral{} }

type webhookEphemeral struct {
	client *clients.Clients
}

type webhookEphemeralModel struct {
	ID            types.String `tfsdk:"id"`
	Endpoint      types.String `tfsdk:"endpoint"`
	Events        types.Set    `tfsdk:"events"`
	Enabled       types.Bool   `tfsdk:"enabled"`
	CreatedAt     types.String `tfsdk:"created_at"`
	SigningSecret types.String `tfsdk:"signing_secret"`
}

func (e *webhookEphemeral) Metadata(_ context.Context, req ephemeral.MetadataRequest, resp *ephemeral.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (e *webhookEphemeral) Schema(_ context.Context, _ ephemeral.SchemaRequest, resp *ephemeral.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Reads a webhook, including its current signing secret, without storing anything in " +
			"state or plan files. Use it to hand the secret to another system, such as a secret store's " +
			"write-only attribute, from a configuration that does not manage the webhook or must not keep the " +
			"secret. It changes nothing in Resend. Requires Terraform 1.10 or later. Ephemeral values can only " +
			"be used where Terraform allows them, such as provider configuration and write-only attributes.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The webhook's ID.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"endpoint": schema.StringAttribute{
				MarkdownDescription: "The URL Resend sends events to.",
				Computed:            true,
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
			"signing_secret": schema.StringAttribute{
				MarkdownDescription: "The secret (`whsec_...`) that verifies the webhook's requests, as it is now: " +
					"rotating it (the `resend_webhook` resource's `rotate_signing_secret_trigger`) changes it.",
				Computed:  true,
				Sensitive: true,
			},
		},
	}
}

func (e *webhookEphemeral) Configure(_ context.Context, req ephemeral.ConfigureRequest, resp *ephemeral.ConfigureResponse) {
	e.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// Open reads the webhook. Nothing is created, so there is nothing to close.
func (e *webhookEphemeral) Open(ctx context.Context, req ephemeral.OpenRequest, resp *ephemeral.OpenResponse) {
	var config webhookEphemeralModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	w, err := e.client.SDK.Webhooks.GetWithContext(ctx, url.PathEscape(config.ID.ValueString()))
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Webhook not found",
				fmt.Sprintf("No Resend webhook has the ID %q.", config.ID.ValueString()))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading webhook", err)
		return
	}
	h := hookFromWebhook(w)
	if h.SigningSecret == "" {
		resp.Diagnostics.AddAttributeError(path.Root("signing_secret"), "Webhook signing secret missing",
			fmt.Sprintf("Resend returned webhook %s without its signing secret.", h.ID))
		return
	}
	result := webhookEphemeralModel{
		ID:            types.StringValue(h.ID),
		Endpoint:      types.StringValue(h.Endpoint),
		Events:        eventsSet(h.Events),
		Enabled:       h.enabled(&resp.Diagnostics),
		CreatedAt:     types.StringValue(h.CreatedAt),
		SigningSecret: types.StringValue(h.SigningSecret),
	}
	resp.Diagnostics.Append(resp.Result.Set(ctx, &result)...)
}
