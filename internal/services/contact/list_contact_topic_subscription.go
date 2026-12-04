package contact

import (
	"context"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework/list"
	listschema "github.com/hashicorp/terraform-plugin-framework/list/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ list.ListResource              = (*topicSubscriptionListResource)(nil)
	_ list.ListResourceWithConfigure = (*topicSubscriptionListResource)(nil)
)

// NewContactTopicSubscriptionListResource returns the
// resend_contact_topic_subscription list resource.
func NewContactTopicSubscriptionListResource() list.ListResource {
	return &topicSubscriptionListResource{}
}

type topicSubscriptionListResource struct {
	client *clients.Clients
}

func (l *topicSubscriptionListResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_topic_subscription"
}

func (l *topicSubscriptionListResource) ListResourceConfigSchema(_ context.Context, _ list.ListResourceSchemaRequest, resp *list.ListResourceSchemaResponse) {
	resp.Schema = listschema.Schema{
		MarkdownDescription: "Lists one contact's topic subscriptions, the topics Resend lists for the contact, " +
			"so `terraform query` can generate `import` blocks for them. Each result is named after the topic. " +
			"`include_resource = true` costs no extra requests.",
		Attributes: map[string]listschema.Attribute{
			"contact_id": contactIDAttribute("topic subscriptions"),
		},
	}
}

func (l *topicSubscriptionListResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	l.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

func (l *topicSubscriptionListResource) List(ctx context.Context, req list.ListRequest, stream *list.ListResultsStream) {
	var config contactListParentConfig
	diags := req.Config.Get(ctx, &config)
	if diags.HasError() {
		stream.Results = list.ListResultsStreamDiagnostics(diags)
		return
	}
	cid, err := contactID(ctx, l.client.SDK, config.ContactID.ValueString())
	if err != nil {
		stream.Results = tfx.ListError("Looking up contact "+config.ContactID.ValueString(), err)
		return
	}
	topics, err := tfx.ListUpTo(ctx, int(req.Limit), func(ctx context.Context, opts *resend.ListOptions) ([]resend.ContactTopic, bool, error) {
		resp, err := l.client.SDK.Contacts.Topics.ListWithOptions(ctx, url.PathEscape(cid), opts)
		return resp.Data, resp.HasMore, err
	}, func(t resend.ContactTopic) string { return t.Id })
	if err != nil {
		stream.Results = tfx.ListError("Listing the contact's topics", err)
		return
	}
	stream.Results = tfx.ListResultsWithIdentity(ctx, req, topics,
		func(t resend.ContactTopic) (map[string]string, string) {
			return map[string]string{"contact_id": cid, "topic_id": t.Id}, t.Name
		},
		func(t resend.ContactTopic, result *list.ListResult) {
			m := topicSubscriptionModel{
				ID:           types.StringValue(pairID(cid, t.Id)),
				ContactID:    types.StringValue(cid),
				TopicID:      types.StringValue(t.Id),
				Subscription: types.StringValue(t.Subscription),
			}
			result.Diagnostics.Append(result.Resource.Set(ctx, &m)...)
		})
}
