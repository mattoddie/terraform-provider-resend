package suppression

import (
	"context"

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
	_ list.ListResource              = (*suppressionListResource)(nil)
	_ list.ListResourceWithConfigure = (*suppressionListResource)(nil)
)

// NewSuppressionListResource returns the resend_suppression list resource.
func NewSuppressionListResource() list.ListResource { return &suppressionListResource{} }

type suppressionListResource struct {
	client *clients.Clients
}

type suppressionListConfig struct {
	Origin types.String `tfsdk:"origin"`
}

func (l *suppressionListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_suppression"
}

func (l *suppressionListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists the suppressions, optionally of one origin, for `terraform query` to generate " +
			"`import` blocks. `include_resource = true` needs no extra requests; `limit` stops paging once reached.",
		Attributes: map[string]listschema.Attribute{
			"origin": listschema.StringAttribute{
				MarkdownDescription: "Only list this origin: `manual`, `bounce` or `complaint`. Omit for all.",
				Optional:            true,
				Validators:          []validator.String{stringvalidator.OneOf(origins...)},
			},
		},
	}
}

func (l *suppressionListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *suppressionListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config suppressionListConfig
	if diags := req.Config.Get(ctx, &config); diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	found, err := listSuppressions(ctx, l.client.SDK, config.Origin.ValueString(), int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing suppressions", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, found,
		func(s resend.SuppressionListEntry) (string, string) { return s.Id, s.Email },
		func(s resend.SuppressionListEntry, result *list.ListResult) {
			m := newModel()
			m.setFromList(s)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
