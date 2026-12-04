package contactproperty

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
	_ list.ListResource              = (*contactPropertyListResource)(nil)
	_ list.ListResourceWithConfigure = (*contactPropertyListResource)(nil)
)

// NewContactPropertyListResource returns the resend_contact_property list
// resource.
func NewContactPropertyListResource() list.ListResource { return &contactPropertyListResource{} }

type contactPropertyListResource struct {
	client *clients.Clients
}

func (l *contactPropertyListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_property"
}

func (l *contactPropertyListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every contact property so `terraform query` can generate `import` " +
			"blocks. Takes no arguments. `include_resource = true` takes each property from the list " +
			"response (whose `fallback_value` uses the Resend SDK's list type, not otherwise checked against " +
			"the API), with no extra requests.",
	}
}

func (l *contactPropertyListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *contactPropertyListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	props, err := listProperties(ctx, l.client.SDK)
	if err != nil {
		stream.Results = tfx.ListError("Listing contact properties", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, props,
		func(p resend.ContactProperty) (string, string) { return p.Id, p.Key },
		func(p resend.ContactProperty, result *list.ListResult) {
			// The SDK's list items have every attribute, so no request per
			// property is needed.
			m := contactPropertyModel{FallbackValue: types.DynamicNull()}
			m.setFromAPI(p)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
