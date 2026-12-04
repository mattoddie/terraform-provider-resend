package contact

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*contactListResource)(nil)
	_ list.ListResourceWithConfigure = (*contactListResource)(nil)
)

// NewContactListResource returns the resend_contact list resource.
func NewContactListResource() list.ListResource { return &contactListResource{} }

type contactListResource struct {
	client *clients.Clients
}

type contactListConfig struct {
	SegmentID types.String `tfsdk:"segment_id"`
}

func (l *contactListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact"
}

func (l *contactListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists the account's contacts, or one segment's, so `terraform query` can " +
			"generate `import` blocks. `include_resource = true` reads each contact in full, one request " +
			"each. With `limit`, reading stops once that many are found; a limit or a segment keeps a large " +
			"account quick to query.",
		Attributes: map[string]listschema.Attribute{
			"segment_id": listschema.StringAttribute{
				MarkdownDescription: "Only list contacts in this segment. Omit to list all.",
				Optional:            true,
			},
		},
	}
}

func (l *contactListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *contactListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config contactListConfig
	diags := req.Config.Get(ctx, &config)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	contacts, err := listContacts(ctx, l.client.SDK, config.SegmentID.ValueString(), int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing contacts", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, contacts,
		func(c resend.Contact) (string, string) { return c.Id, c.Email },
		func(c resend.Contact, result *list.ListResult) {
			l.readResource(ctx, c.Id, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *contactListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	c, err := l.client.SDK.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: url.PathEscape(id)})
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading contact "+id, err)
		return
	}
	m := contactModel{Email: tfx.NewLowercaseEqualNull(), Properties: types.DynamicNull()}
	m.setFromAPI(c, true)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
