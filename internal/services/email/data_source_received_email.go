package email

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/datasource"
	"github.com/hashicorp/terraform-plugin-framework/datasource/schema"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ datasource.DataSource              = (*receivedEmailDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*receivedEmailDataSource)(nil)
)

// NewReceivedEmailDataSource returns the resend_received_email data source.
func NewReceivedEmailDataSource() datasource.DataSource { return &receivedEmailDataSource{} }

type receivedEmailDataSource struct {
	client *clients.Clients
}

type receivedEmailModel struct {
	ID          types.String            `tfsdk:"id"`
	From        types.String            `tfsdk:"from"`
	To          []types.String          `tfsdk:"to"`
	Cc          []types.String          `tfsdk:"cc"`
	Bcc         []types.String          `tfsdk:"bcc"`
	ReplyTo     []types.String          `tfsdk:"reply_to"`
	ReceivedFor []types.String          `tfsdk:"received_for"`
	Subject     types.String            `tfsdk:"subject"`
	HTML        types.String            `tfsdk:"html"`
	Text        types.String            `tfsdk:"text"`
	Headers     map[string]types.String `tfsdk:"headers"`
	MessageID   types.String            `tfsdk:"message_id"`
	Attachments []attachmentMetaModel   `tfsdk:"attachments"`
	CreatedAt   types.String            `tfsdk:"created_at"`
	// Authentication is nil when Resend reports none.
	Authentication *authenticationModel `tfsdk:"authentication"`
}

type authenticationModel struct {
	SPF   types.String `tfsdk:"spf"`
	DKIM  types.String `tfsdk:"dkim"`
	DMARC types.String `tfsdk:"dmarc"`
}

func (d *receivedEmailDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_received_email"
}

func (d *receivedEmailDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up an email received on a receiving domain or inbox by ID: addresses, subject, " +
			"content, headers, SPF, DKIM and DMARC results, and attachment metadata. The raw message and " +
			"attachment content are not read.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the received email.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"from":         schema.StringAttribute{MarkdownDescription: "The sender.", Computed: true},
			"to":           addressesAttribute("The addresses in the `To` header."),
			"cc":           addressesAttribute("The addresses in the `Cc` header; empty or null if none."),
			"bcc":          addressesAttribute("The blind-copied addresses known to Resend; empty or null if none."),
			"reply_to":     addressesAttribute("The addresses in the `Reply-To` header; empty or null if none."),
			"received_for": addressesAttribute("The envelope recipients on your domain."),
			"subject":      schema.StringAttribute{MarkdownDescription: "The subject.", Computed: true},
			"html": schema.StringAttribute{
				MarkdownDescription: "The HTML body; null if none. Sensitive, as bodies often hold magic links, " +
					"one-time codes or password-reset URLs.",
				Computed:  true,
				Sensitive: true,
			},
			"text": schema.StringAttribute{
				MarkdownDescription: "The plain-text body; null if none. Sensitive, as bodies often hold magic links, " +
					"one-time codes or password-reset URLs.",
				Computed:  true,
				Sensitive: true,
			},
			"headers": schema.MapAttribute{
				MarkdownDescription: "The headers by name. Non-string values hold their JSON.",
				ElementType:         types.StringType,
				Computed:            true,
			},
			"message_id":  schema.StringAttribute{MarkdownDescription: "The email's `Message-ID` header.", Computed: true},
			"attachments": attachmentsAttribute(),
			"created_at":  schema.StringAttribute{MarkdownDescription: "When the email was received, as the API returns it.", Computed: true},
			"authentication": schema.SingleNestedAttribute{
				MarkdownDescription: "The SPF, DKIM and DMARC results of the receiving mail server, each `pass`, " +
					"`fail`, `gray`, `processing_failed` or `unknown`; null for emails received before Resend " +
					"reported them.",
				Computed: true,
				Attributes: map[string]schema.Attribute{
					"spf": schema.StringAttribute{
						MarkdownDescription: "The SPF result; `gray` means none, softfail or neutral.",
						Computed:            true,
					},
					"dkim": schema.StringAttribute{
						MarkdownDescription: "The DKIM result; `gray` means the message is unsigned or signed by a " +
							"domain other than the `From` domain.",
						Computed: true,
					},
					"dmarc": schema.StringAttribute{
						MarkdownDescription: "The DMARC result; `gray` means SPF or DKIM passed but the domain has no " +
							"DMARC policy or uses `p=none`.",
						Computed: true,
					},
				},
			},
		},
	}
}

func (d *receivedEmailDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *receivedEmailDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config receivedEmailModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.ID.ValueString()
	e, err := d.client.X.GetReceivedEmail(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Received email not found",
				fmt.Sprintf("No email received by Resend has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading received email", err)
		return
	}
	state := receivedEmailModel{
		ID:          types.StringValue(e.ID),
		From:        types.StringValue(e.From),
		To:          addressValues(e.To),
		Cc:          addressValues(e.Cc),
		Bcc:         addressValues(e.Bcc),
		ReplyTo:     addressValues(e.ReplyTo),
		ReceivedFor: addressValues(e.ReceivedFor),
		Subject:     types.StringValue(e.Subject),
		HTML:        types.StringPointerValue(e.HTML),
		Text:        types.StringPointerValue(e.Text),
		MessageID:   types.StringPointerValue(e.MessageID),
		Attachments: attachmentValues(e.Attachments),
		CreatedAt:   types.StringValue(e.CreatedAt),
	}
	if a := e.Authentication; a != nil {
		state.Authentication = &authenticationModel{
			SPF:   types.StringPointerValue(a.SPF),
			DKIM:  types.StringPointerValue(a.DKIM),
			DMARC: types.StringPointerValue(a.DMARC),
		}
	}
	if e.Headers != nil {
		state.Headers = map[string]types.String{}
		for k, raw := range e.Headers {
			var s string
			if json.Unmarshal(raw, &s) != nil {
				s = string(raw)
			}
			state.Headers[k] = types.StringValue(s)
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}
