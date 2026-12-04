package domain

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
	_ list.ListResource              = (*domainListResource)(nil)
	_ list.ListResourceWithConfigure = (*domainListResource)(nil)
)

// NewDomainListResource returns the resend_domain list resource.
func NewDomainListResource() list.ListResource { return &domainListResource{} }

type domainListResource struct {
	client *clients.Clients
}

func (l *domainListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_domain"
}

func (l *domainListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every domain so `terraform query` can generate `import` blocks. Takes no " +
			"arguments. `include_resource = true` reads each domain in full, one request each; `tls`, " +
			"`custom_return_path` and `dns_provider` are null, as after an import.",
	}
}

func (l *domainListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *domainListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	domains, err := listDomains(ctx, l.client.X, int(req.Limit))
	if err != nil {
		stream.Results = tfx.ListError("Listing domains", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, domains,
		func(d resendx.Domain) (string, string) { return d.Id, d.Name },
		func(d resendx.Domain, result *list.ListResult) {
			l.readResource(ctx, d.Id, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *domainListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	d, err := l.client.X.GetDomain(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading domain "+id, err)
		return
	}
	m := domainModel{
		CustomReturnPath: types.StringNull(),
		TLS:              types.StringNull(),
		DNSProvider:      types.StringNull(),
	}
	m.setFromAPI(d.Domain)
	m.setTracking(d, types.BoolNull(), types.BoolNull())
	result.Diagnostics.Append(m.setRecords(d.Records, types.MapNull(recordObjectType))...)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
