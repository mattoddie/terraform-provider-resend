package template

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
	_ list.ListResource              = (*templateListResource)(nil)
	_ list.ListResourceWithConfigure = (*templateListResource)(nil)
)

// NewTemplateListResource returns the resend_template list resource.
func NewTemplateListResource() list.ListResource { return &templateListResource{} }

type templateListResource struct {
	client *clients.Clients
}

func (l *templateListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_template"
}

func (l *templateListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every template for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` reads each in full (one request per template); `publish` is `true`, as " +
			"after an import.",
	}
}

func (l *templateListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *templateListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	templates, err := listTemplates(ctx, l.client.SDK, int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing templates", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, templates,
		func(t *resend.TemplateListItem) (string, string) { return t.Id, t.Name },
		func(t *resend.TemplateListItem, result *list.ListResult) {
			l.readResource(ctx, t.Id, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *templateListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	t, err := l.client.X.GetTemplate(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading template "+id, err)
		return
	}
	m := templateModel{templateFields: templateFieldsFromAPI(t), Publish: types.BoolValue(true)}
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
