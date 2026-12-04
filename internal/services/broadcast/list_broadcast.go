package broadcast

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*broadcastListResource)(nil)
	_ list.ListResourceWithConfigure = (*broadcastListResource)(nil)
)

// NewBroadcastListResource returns the resend_broadcast list resource.
func NewBroadcastListResource() list.ListResource { return &broadcastListResource{} }

type broadcastListResource struct {
	client *clients.Clients
}

func (l *broadcastListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_broadcast"
}

func (l *broadcastListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists the account's broadcasts, in any status, so `terraform query` can " +
			"generate `import` blocks. Takes no arguments. Sent broadcasts are listed too; an imported one " +
			"cannot be changed. `include_resource = true` reads each broadcast in full, one request each. " +
			"With `limit`, reading stops once that many are found.",
	}
}

func (l *broadcastListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *broadcastListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	broadcasts, err := listBroadcasts(ctx, l.client.X, int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing broadcasts", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, broadcasts,
		func(b resendx.Broadcast) (string, string) { return b.ID, displayName(b) },
		func(b resendx.Broadcast, result *list.ListResult) {
			l.readResource(ctx, b.ID, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *broadcastListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	b, err := l.client.X.GetBroadcast(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading broadcast "+id, err)
		return
	}
	m := broadcastModel{ReplyTo: types.ListNull(types.StringType)}
	m.setFromAPI(b)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
