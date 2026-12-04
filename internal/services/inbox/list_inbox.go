package inbox

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*inboxListResource)(nil)
	_ list.ListResourceWithConfigure = (*inboxListResource)(nil)
)

// NewInboxListResource returns the resend_inbox list resource.
func NewInboxListResource() list.ListResource { return &inboxListResource{} }

type inboxListResource struct {
	client *clients.Clients
}

func (l *inboxListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox"
}

func (l *inboxListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists the inboxes for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` reads each in full (one request per inbox); `limit` stops paging once " +
			"reached.",
	}
}

func (l *inboxListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *inboxListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	found, err := listInboxes(ctx, l.client.SDK, int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing inboxes", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, found,
		func(i resend.InboxListItem) (string, string) { return i.Id, i.EmailAddress },
		func(i resend.InboxListItem, result *list.ListResult) {
			// The list lacks the receiving address, so read each inbox.
			in, err := l.client.SDK.Inboxes.GetWithContext(ctx, i.Id)
			if err != nil {
				tfx.AddError(&result.Diagnostics, "Reading inbox "+i.Id, err)
			} else {
				m := newInboxModel()
				m.setFromGet(in)
				result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
			}
		})
}
