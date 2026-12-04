package topic

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*topicListResource)(nil)
	_ list.ListResourceWithConfigure = (*topicListResource)(nil)
)

// NewTopicListResource returns the resend_topic list resource.
func NewTopicListResource() list.ListResource { return &topicListResource{} }

type topicListResource struct {
	client *clients.Clients
}

func (l *topicListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_topic"
}

func (l *topicListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists every topic for `terraform query` to generate `import` blocks. " +
			"`include_resource = true` reads each in full (one request per topic).",
	}
}

func (l *topicListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *topicListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	topics, err := listTopics(ctx, l.client.X)
	if err != nil {
		stream.Results = tfx.ListError("Listing topics", err)
		return
	}
	stream.Results = tfx.ListResults(ctx, req, topics,
		func(t resendx.Topic) (string, string) { return t.ID, t.Name },
		func(t resendx.Topic, result *list.ListResult) {
			l.readResource(ctx, t.ID, result)
		})
}

// readResource fills result.Resource as Read would after an import.
func (l *topicListResource) readResource(ctx context.Context, id string, result *list.ListResult) {
	t, err := l.client.X.GetTopic(ctx, id)
	if err != nil {
		tfx.AddError(&result.Diagnostics, "Reading topic "+id, err)
		return
	}
	var m topicModel
	m.setFromAPI(t)
	result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
}
