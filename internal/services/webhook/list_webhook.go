package webhook

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*webhookListResource)(nil)
	_ list.ListResourceWithConfigure = (*webhookListResource)(nil)
)

// NewWebhookListResource returns the resend_webhook list resource.
func NewWebhookListResource() list.ListResource { return &webhookListResource{} }

type webhookListResource struct {
	client *clients.Clients
}

func (l *webhookListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_webhook"
}

func (l *webhookListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every webhook for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` needs no extra requests; `signing_secret` is null (list items do " +
			"not carry it; the refresh after an import reads it) and `rotate_signing_secret_trigger` is null, as " +
			"after an import.",
	}
}

func (l *webhookListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *webhookListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	hooks, err := listWebhooks(ctx, l.client.SDK)
	if err != nil {
		stream.Results = tfx.ListError("Listing webhooks", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, hooks,
		func(w resend.WebhookInList) (string, string) { return w.Id, fmt.Sprintf("%s (%s)", w.Endpoint, w.Id) },
		func(w resend.WebhookInList, result *list.ListResult) {
			m := webhookModel{
				RotateTrigger: types.StringNull(),
				SigningSecret: types.StringNull(),
			}
			m.setFromAPI(hookFromList(w), &result.Diagnostics)
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
