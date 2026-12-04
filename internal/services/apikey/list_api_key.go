package apikey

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
	_ list.ListResource              = (*apiKeyListResource)(nil)
	_ list.ListResourceWithConfigure = (*apiKeyListResource)(nil)
)

// NewAPIKeyListResource returns the resend_api_key list resource.
func NewAPIKeyListResource() list.ListResource { return &apiKeyListResource{} }

type apiKeyListResource struct {
	client *clients.Clients
}

func (l *apiKeyListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_api_key"
}

func (l *apiKeyListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every API key so `terraform query` can generate `import` blocks. Takes " +
			"no arguments. `include_resource = true` needs no extra requests; `token`, `permission` and " +
			"`domain_id` are null, as after an import.",
	}
}

func (l *apiKeyListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *apiKeyListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	keys, err := listAPIKeys(ctx, l.client.SDK)
	if err != nil {
		stream.Results = tfx.ListError("Listing API keys", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, keys,
		func(k resend.ApiKey) (string, string) { return k.Id, k.Name },
		func(k resend.ApiKey, result *list.ListResult) {
			m := apiKeyModel{
				Permission: types.StringNull(),
				DomainID:   types.StringNull(),
				Token:      types.StringNull(),
			}
			m.setFromAPI(k)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
