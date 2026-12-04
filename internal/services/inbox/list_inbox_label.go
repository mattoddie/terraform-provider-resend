package inbox

import (
	"context"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*labelListResource)(nil)
	_ list.ListResourceWithConfigure = (*labelListResource)(nil)
)

// NewInboxLabelListResource returns the resend_inbox_label list resource.
func NewInboxLabelListResource() list.ListResource { return &labelListResource{} }

type labelListResource struct {
	client *clients.Clients
}

type labelListConfig struct {
	InboxID types.String `tfsdk:"inbox_id"`
}

func (l *labelListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_inbox_label"
}

func (l *labelListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists one inbox's labels, so `terraform query` can generate `import` blocks for " +
			"them. Each result is named after the label. Resend returns every label in one request, so " +
			"`include_resource = true` costs nothing more.",
		Attributes: map[string]listschema.Attribute{
			"inbox_id": listschema.StringAttribute{
				MarkdownDescription: "The inbox whose labels to list: its ID, or its email address, which costs " +
					"one more request to look up the ID. Required.",
				Required:   true,
				Validators: []validator.String{stringvalidator.LengthAtLeast(1)},
			},
		},
	}
}

func (l *labelListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *labelListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config labelListConfig
	diags := req.Config.Get(ctx, &config)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	inboxID := config.InboxID.ValueString()
	if strings.Contains(inboxID, "@") {
		in, err := l.client.SDK.Inboxes.GetWithContext(ctx, inboxID)
		if err != nil {
			stream.Results = tfx.ListError("Looking up inbox "+inboxID, err)
			return
		}
		inboxID = in.Id
	}
	labels, err := l.client.SDK.Inboxes.Labels.ListWithContext(ctx, inboxID)
	if err != nil {
		stream.Results = tfx.ListError("Listing inbox labels", err)
		return
	}
	stream.Results = tfx.ListResultsWithIdentity(ctx, req, labels.Data,
		func(lb resend.InboxLabel) (map[string]string, string) {
			return map[string]string{"inbox_id": inboxID, "label_id": lb.Id}, lb.Name
		},
		func(lb resend.InboxLabel, result *list.ListResult) {
			m := labelModel{InboxID: types.StringValue(inboxID), Color: tfx.NewLowercaseEqualNull()}
			m.setFromAPI(lb)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
