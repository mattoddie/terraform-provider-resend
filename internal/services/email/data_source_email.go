package email

import (
	"context"
	"fmt"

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
	_ datasource.DataSource              = (*emailDataSource)(nil)
	_ datasource.DataSourceWithConfigure = (*emailDataSource)(nil)
)

// NewEmailDataSource returns the resend_email data source.
func NewEmailDataSource() datasource.DataSource { return &emailDataSource{} }

type emailDataSource struct {
	client *clients.Clients
}

type attachmentMetaModel struct {
	ID                 types.String `tfsdk:"id"`
	Filename           types.String `tfsdk:"filename"`
	ContentType        types.String `tfsdk:"content_type"`
	ContentDisposition types.String `tfsdk:"content_disposition"`
	ContentID          types.String `tfsdk:"content_id"`
}

type emailDataSourceModel struct {
	ID          types.String          `tfsdk:"id"`
	From        types.String          `tfsdk:"from"`
	To          []types.String        `tfsdk:"to"`
	Cc          []types.String        `tfsdk:"cc"`
	Bcc         []types.String        `tfsdk:"bcc"`
	ReplyTo     []types.String        `tfsdk:"reply_to"`
	Subject     types.String          `tfsdk:"subject"`
	HTML        types.String          `tfsdk:"html"`
	Text        types.String          `tfsdk:"text"`
	LastEvent   types.String          `tfsdk:"last_event"`
	ScheduledAt types.String          `tfsdk:"scheduled_at"`
	MessageID   types.String          `tfsdk:"message_id"`
	Tags        []tagModel            `tfsdk:"tags"`
	Attachments []attachmentMetaModel `tfsdk:"attachments"`
	CreatedAt   types.String          `tfsdk:"created_at"`
}

// attachmentsAttribute lists attachments as metadata only.
func attachmentsAttribute() schema.ListNestedAttribute {
	computed := func(d string) schema.StringAttribute {
		return schema.StringAttribute{MarkdownDescription: d, Computed: true}
	}
	return schema.ListNestedAttribute{
		MarkdownDescription: "The attachments' metadata; their content and download URLs are not read.",
		Computed:            true,
		NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
			"id":                  computed("The ID of the attachment."),
			"filename":            computed("The attachment's file name."),
			"content_type":        computed("The attachment's MIME type."),
			"content_disposition": computed("`attachment`, or `inline` for an inline attachment."),
			"content_id":          computed("The content ID of an inline attachment; null otherwise."),
		}},
	}
}

func addressesAttribute(d string) schema.ListAttribute {
	return schema.ListAttribute{MarkdownDescription: d, ElementType: types.StringType, Computed: true}
}

func (d *emailDataSource) Metadata(_ context.Context, req datasource.MetadataRequest, resp *datasource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_email"
}

func (d *emailDataSource) Schema(_ context.Context, _ datasource.SchemaRequest, resp *datasource.SchemaResponse) {
	resp.Schema = schema.Schema{
		MarkdownDescription: "Looks up a sent email by ID: addresses, subject, content, delivery status and " +
			"attachment metadata.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "The ID of the sent email.",
				Required:            true,
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"from":     schema.StringAttribute{MarkdownDescription: "The sender.", Computed: true},
			"to":       addressesAttribute("The recipients."),
			"cc":       addressesAttribute("The copied addresses; empty or null if none."),
			"bcc":      addressesAttribute("The blind-copied addresses; empty or null if none."),
			"reply_to": addressesAttribute("The reply-to addresses; empty or null if none."),
			"subject":  schema.StringAttribute{MarkdownDescription: "The subject.", Computed: true},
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
			"last_event": schema.StringAttribute{
				MarkdownDescription: "The email's latest delivery event, for example `sent`, `delivered`, " +
					"`bounced`, `scheduled` or `canceled`.",
				Computed: true,
			},
			"scheduled_at": schema.StringAttribute{
				MarkdownDescription: "When a scheduled email is or was due, as the API returns it; null if sent at once.",
				Computed:            true,
			},
			"message_id": schema.StringAttribute{
				MarkdownDescription: "The email's `Message-ID` header; null until it is sent.",
				Computed:            true,
			},
			"tags": schema.ListNestedAttribute{
				MarkdownDescription: "The email's tags; null if it has none.",
				Computed:            true,
				NestedObject: schema.NestedAttributeObject{Attributes: map[string]schema.Attribute{
					"name":  schema.StringAttribute{MarkdownDescription: "The tag's name.", Computed: true},
					"value": schema.StringAttribute{MarkdownDescription: "The tag's value.", Computed: true},
				}},
			},
			"attachments": attachmentsAttribute(),
			"created_at":  schema.StringAttribute{MarkdownDescription: "When the email was created, as the API returns it.", Computed: true},
		},
	}
}

func (d *emailDataSource) Configure(_ context.Context, req datasource.ConfigureRequest, resp *datasource.ConfigureResponse) {
	d.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (d *emailDataSource) Read(ctx context.Context, req datasource.ReadRequest, resp *datasource.ReadResponse) {
	var config emailDataSourceModel
	resp.Diagnostics.Append(req.Config.Get(ctx, &config)...)
	if resp.Diagnostics.HasError() {
		return
	}
	id := config.ID.ValueString()
	e, err := d.client.X.GetEmail(ctx, id)
	if err != nil {
		if resendx.IsNotFound(err) {
			resp.Diagnostics.AddAttributeError(path.Root("id"), "Email not found",
				fmt.Sprintf("No email sent through Resend has the ID %q.", id))
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading email", err)
		return
	}
	atts, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resendx.AttachmentMeta, bool, error) {
		return d.client.X.ListEmailAttachments(ctx, id, opts)
	}, func(a resendx.AttachmentMeta) string { return a.ID })
	// The email exists, so a 404 here can only mean it has no attachments.
	if resendx.IsNotFound(err) {
		atts, err = nil, nil
	}
	if err != nil {
		tfx.AddError(&resp.Diagnostics, "Listing email attachments", err)
		return
	}
	state := emailDataSourceModel{
		ID:          types.StringValue(e.ID),
		From:        types.StringValue(e.From),
		To:          addressValues(e.To),
		Cc:          addressValues(e.Cc),
		Bcc:         addressValues(e.Bcc),
		ReplyTo:     addressValues(e.ReplyTo),
		Subject:     types.StringValue(e.Subject),
		HTML:        types.StringPointerValue(e.HTML),
		Text:        types.StringPointerValue(e.Text),
		LastEvent:   types.StringValue(e.LastEvent),
		ScheduledAt: types.StringPointerValue(e.ScheduledAt),
		MessageID:   types.StringPointerValue(e.MessageID),
		Attachments: attachmentValues(atts),
		CreatedAt:   types.StringValue(e.CreatedAt),
	}
	if e.Tags != nil {
		state.Tags = []tagModel{}
		for _, t := range e.Tags {
			state.Tags = append(state.Tags, tagModel{Name: types.StringValue(t.Name), Value: types.StringValue(t.Value)})
		}
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
}

// addressValues maps an address list; null stays null, and null entries (the
// API answers [null] for none) are dropped.
func addressValues(api []string) []types.String {
	if api == nil {
		return nil
	}
	out := []types.String{}
	for _, a := range api {
		if a != "" {
			out = append(out, types.StringValue(a))
		}
	}
	return out
}

func attachmentValues(api []resendx.AttachmentMeta) []attachmentMetaModel {
	out := []attachmentMetaModel{}
	for _, a := range api {
		out = append(out, attachmentMetaModel{
			ID:                 types.StringValue(a.ID),
			Filename:           types.StringPointerValue(a.Filename),
			ContentType:        types.StringPointerValue(a.ContentType),
			ContentDisposition: types.StringPointerValue(a.ContentDisposition),
			ContentID:          types.StringPointerValue(a.ContentID),
		})
	}
	return out
}
