package inbox

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*agentListResource)(nil)
	_ list.ListResourceWithConfigure = (*agentListResource)(nil)
)

// NewInboxAgentListResource returns the resend_inbox_agent list resource.
func NewInboxAgentListResource() list.ListResource { return &agentListResource{} }

type agentListResource struct {
	client *clients.Clients
}

type agentListConfig struct {
	InboxID types.String `tfsdk:"inbox_id"`
}

// agentListItem is an inbox whose agent settings are listed.
type agentListItem struct {
	id, address string
}

func (l *agentListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox_agent"
}

func (l *agentListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists inbox agent settings, which every inbox has, so `terraform query` can " +
			"generate `import` blocks for them: one inbox's, or every inbox's. Each result is named after the " +
			"inbox's address. `include_resource = true` reads each inbox's settings, one request each, and " +
			"takes every setting, as an import does.",
		Attributes: map[string]listschema.Attribute{
			"inbox_id": listschema.StringAttribute{
				MarkdownDescription: "The inbox whose agent settings to list: its ID or email address. Omit to " +
					"list every inbox's.",
				Optional:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (l *agentListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *agentListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config agentListConfig
	diags := req.Config.Get(ctx, &config)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	var items []agentListItem
	if key := config.InboxID.ValueString(); key != "" {
		in, err := l.client.SDK.Inboxes.GetWithContext(ctx, key)
		if err != nil {
			stream.Results = tfx.ListError("Reading inbox "+key, err)
			return
		}
		items = []agentListItem{{in.Id, in.EmailAddress}}
	} else {
		found, err := listInboxes(ctx, l.client.SDK, int(req.Limit))
		if err != nil {
			stream.Results = tfx.ListError("Listing inboxes", err)
			return
		}
		for _, in := range found {
			items = append(items, agentListItem{in.Id, in.EmailAddress})
		}
	}
	stream.Results = tfx.ListResults(ctx, req, items,
		func(i agentListItem) (string, string) { return i.id, i.address },
		func(i agentListItem, result *list.ListResult) {
			a, err := l.client.SDK.Inboxes.Agent.GetWithContext(ctx, i.id)
			if err != nil {
				tfx.AddError(&result.Diagnostics, "Reading the agent settings of inbox "+i.id, err)
				return
			}
			m := newAgentModel()
			m.ID, m.InboxID = types.StringValue(i.id), types.StringValue(i.id)
			m.setFromAPI(ctx, a, true, &result.Diagnostics)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
