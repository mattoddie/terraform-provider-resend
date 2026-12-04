package automation

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-jsontypes/jsontypes"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*automationListResource)(nil)
	_ list.ListResourceWithConfigure = (*automationListResource)(nil)
)

// NewAutomationListResource returns the resend_automation list resource.
func NewAutomationListResource() list.ListResource { return &automationListResource{} }

type automationListResource struct {
	client *clients.Clients
}

func (l *automationListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_automation"
}

func (l *automationListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every automation, enabled or not, so `terraform query` can generate " +
			"`import` blocks. Takes no arguments. `include_resource = true` reads each automation in full, " +
			"one request each. With `limit`, reading stops once that many are found.",
	}
}

func (l *automationListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *automationListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	automations, err := listAutomations(ctx, l.client, "", int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing automations", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, automations,
		func(a resend.AutomationListItem) (string, string) { return a.Id, a.Name },
		func(a resend.AutomationListItem, result *list.ListResult) {
			l.readResource(ctx, a.Id, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *automationListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	a, err := l.client.X.GetAutomation(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading automation "+id, err)
		return
	}
	m := automationModel{Steps: jsontypes.NewNormalizedNull(), Connections: jsontypes.NewNormalizedNull()}
	m.setFromAPI(a, &result.Diagnostics)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
