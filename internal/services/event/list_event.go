package event

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*eventListResource)(nil)
	_ list.ListResourceWithConfigure = (*eventListResource)(nil)
)

// NewEventListResource returns the resend_event list resource.
func NewEventListResource() list.ListResource { return &eventListResource{} }

type eventListResource struct {
	client *clients.Clients
}

func (l *eventListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_event"
}

func (l *eventListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every event definition for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` needs no extra requests; `limit` stops paging once reached.",
	}
}

func (l *eventListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *eventListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	events, err := listEvents(ctx, l.client, int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing events", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, events,
		func(e resend.EventSummary) (string, string) { return e.Id, e.Name },
		func(e resend.EventSummary, result *list.ListResult) {
			m := eventModel{
				ID: types.StringValue(e.Id), Name: types.StringValue(e.Name), Schema: schemaValue(e.Schema),
				CreatedAt: types.StringValue(e.CreatedAt),
			}
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
