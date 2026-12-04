package contact

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

var (
	_ resource.Resource                = (*topicSubscriptionResource)(nil)
	_ resource.ResourceWithConfigure   = (*topicSubscriptionResource)(nil)
	_ resource.ResourceWithImportState = (*topicSubscriptionResource)(nil)
	_ resource.ResourceWithIdentity    = (*topicSubscriptionResource)(nil)
)

// NewContactTopicSubscriptionResource returns the
// resend_contact_topic_subscription resource.
func NewContactTopicSubscriptionResource() resource.Resource { return &topicSubscriptionResource{} }

type topicSubscriptionResource struct {
	client *clients.Clients
}

type topicSubscriptionModel struct {
	ID           types.String `tfsdk:"id"`
	ContactID    types.String `tfsdk:"contact_id"`
	TopicID      types.String `tfsdk:"topic_id"`
	Subscription types.String `tfsdk:"subscription"`
}

func (r *topicSubscriptionResource) Metadata(_ context.Context, req resource.MetadataRequest, resp *resource.MetadataResponse) {
	resp.TypeName = req.ProviderTypeName + "_contact_topic_subscription"
}

func (r *topicSubscriptionResource) Schema(_ context.Context, _ resource.SchemaRequest, resp *resource.SchemaResponse) {
	resp.Schema = schema.Schema{
		Version: 0,
		MarkdownDescription: "Sets whether a contact is subscribed to a topic. Resend cannot remove a " +
			"subscription, so **destroying this resource sets it back to the topic's " +
			"`default_subscription`**, read at destroy time; if the topic is gone, the resource is just " +
			"removed from state. A subscription changed outside Terraform (for example on the unsubscribe " +
			"page) shows as a change to revert. Import with `<contact_id>/<topic_id>` (the contact may be " +
			"given by email) or by identity.",
		Attributes: map[string]schema.Attribute{
			"id": schema.StringAttribute{
				MarkdownDescription: "`<contact_id>/<topic_id>`.",
				Computed:            true,
				PlanModifiers:       []planmodifier.String{tfx.UseNonNullStateForUnknownString()},
			},
			"contact_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the contact. **Changing it forces a new resource.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"topic_id": schema.StringAttribute{
				MarkdownDescription: "The ID of the topic. **Changing it forces a new resource.**",
				Required:            true,
				PlanModifiers:       []planmodifier.String{stringplanmodifier.RequiresReplace()},
				Validators:          []validator.String{stringvalidator.LengthAtLeast(1)},
			},
			"subscription": schema.StringAttribute{
				MarkdownDescription: "The contact's subscription to the topic: `opt_in` (subscribed) or `opt_out` " +
					"(not subscribed). Updated in place.",
				Required:   true,
				Validators: []validator.String{stringvalidator.OneOf("opt_in", "opt_out")},
			},
		},
	}
}

func (r *topicSubscriptionResource) IdentitySchema(_ context.Context, _ resource.IdentitySchemaRequest, resp *resource.IdentitySchemaResponse) {
	resp.IdentitySchema = pairIdentitySchema("topic_id", "The ID of the topic.")
}

func (r *topicSubscriptionResource) Configure(_ context.Context, req resource.ConfigureRequest, resp *resource.ConfigureResponse) {
	r.client = clients.FromResource(req.ProviderData, &resp.Diagnostics)
}

// setSubscription sets the contact's subscription to the topic.
func (r *topicSubscriptionResource) setSubscription(ctx context.Context, contactID, topicID, subscription string) error {
	_, err := r.client.SDK.Contacts.Topics.UpdateWithContext(ctx, &resend.UpdateContactTopicsRequest{
		Id:     url.PathEscape(contactID),
		Topics: []resend.TopicSubscriptionUpdate{{Id: topicID, Subscription: subscription}},
	})
	return err
}

// subscription returns the contact's subscription to the topic, and whether
// the contact's topic list has the topic.
func (r *topicSubscriptionResource) subscription(ctx context.Context, contactID, topicID string) (string, bool, error) {
	topics, err := tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.ContactTopic, bool, error) {
		resp, err := r.client.SDK.Contacts.Topics.ListWithOptions(ctx, url.PathEscape(contactID), opts)
		return resp.Data, resp.HasMore, err
	}, func(t resend.ContactTopic) string { return t.Id })
	if err != nil {
		return "", false, err
	}
	for _, t := range topics {
		if t.Id == topicID {
			return t.Subscription, true, nil
		}
	}
	return "", false, nil
}

func (r *topicSubscriptionResource) Create(ctx context.Context, req resource.CreateRequest, resp *resource.CreateResponse) {
	var plan topicSubscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cid, tid := plan.ContactID.ValueString(), plan.TopicID.ValueString()
	if err := r.setSubscription(ctx, cid, tid, plan.Subscription.ValueString()); err != nil {
		tfx.AddError(&resp.Diagnostics, "Setting topic subscription", err)
		return
	}

	// The subscription is set from here on, so state is always saved; if the
	// read-back fails, Terraform taints it.
	state := plan
	state.ID = types.StringValue(pairID(cid, tid))
	defer func() {
		resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
		setPairIdentity(ctx, resp.Identity, "topic_id", cid, tid, &resp.Diagnostics)
	}()
	sub, found, err := r.subscription(ctx, cid, tid)
	switch {
	case err != nil:
		tfx.AddError(&resp.Diagnostics, "Reading the new topic subscription", err)
	case !found:
		resp.Diagnostics.AddWarning("Topic subscription not listed",
			fmt.Sprintf("Resend accepted the subscription of contact %s to topic %s, but does not list it among the contact's topics.", cid, tid))
	default:
		state.Subscription = types.StringValue(sub)
	}
}

// Read lists the contact's topics: when the contact is gone or the topic is
// not listed, the resource is removed from state.
func (r *topicSubscriptionResource) Read(ctx context.Context, req resource.ReadRequest, resp *resource.ReadResponse) {
	var state topicSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cid, tid := state.ContactID.ValueString(), state.TopicID.ValueString()
	sub, found, err := r.subscription(ctx, cid, tid)
	if err != nil {
		if resendx.IsNotFound(err) {
			removePair(ctx, resp, "topic_id", cid, tid)
			return
		}
		tfx.AddError(&resp.Diagnostics, "Reading the contact's topics", err)
		return
	}
	if !found {
		removePair(ctx, resp, "topic_id", cid, tid)
		return
	}
	state.ID = types.StringValue(pairID(cid, tid))
	state.Subscription = types.StringValue(sub)
	resp.Diagnostics.Append(resp.State.Set(ctx, &state)...)
	setPairIdentity(ctx, resp.Identity, "topic_id", cid, tid, &resp.Diagnostics)
}

func (r *topicSubscriptionResource) Update(ctx context.Context, req resource.UpdateRequest, resp *resource.UpdateResponse) {
	var plan, state topicSubscriptionModel
	resp.Diagnostics.Append(req.Plan.Get(ctx, &plan)...)
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	cid, tid := state.ContactID.ValueString(), state.TopicID.ValueString()
	if err := r.setSubscription(ctx, cid, tid, plan.Subscription.ValueString()); err != nil {
		tfx.AddError(&resp.Diagnostics, "Updating topic subscription", err)
		return
	}

	// If the read-back fails, state keeps what was written.
	newState := plan
	newState.ID = state.ID
	sub, found, err := r.subscription(ctx, cid, tid)
	switch {
	case err != nil:
		tfx.AddError(&resp.Diagnostics, "Reading topic subscription after update", err)
	case found:
		newState.Subscription = types.StringValue(sub)
	}
	resp.Diagnostics.Append(resp.State.Set(ctx, &newState)...)
	setPairIdentity(ctx, resp.Identity, "topic_id", cid, tid, &resp.Diagnostics)
}

// Delete sets the subscription back to the topic's default_subscription. A
// topic or contact that no longer exists leaves nothing to do.
func (r *topicSubscriptionResource) Delete(ctx context.Context, req resource.DeleteRequest, resp *resource.DeleteResponse) {
	var state topicSubscriptionModel
	resp.Diagnostics.Append(req.State.Get(ctx, &state)...)
	if resp.Diagnostics.HasError() {
		return
	}
	topic, err := r.client.X.GetTopic(ctx, state.TopicID.ValueString())
	if err != nil {
		if !resendx.IsNotFound(err) {
			tfx.AddError(&resp.Diagnostics, "Reading the topic's default subscription", err)
		}
		return
	}
	err = r.setSubscription(ctx, state.ContactID.ValueString(), topic.ID, topic.DefaultSubscription)
	if err != nil && !resendx.IsNotFound(err) {
		tfx.AddError(&resp.Diagnostics, "Restoring the topic's default subscription", err)
	}
}

// ImportState imports by "<contact_id>/<topic_id>" or by identity.
func (r *topicSubscriptionResource) ImportState(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse) {
	importPair(ctx, req, resp, r.client.SDK, "topic_id")
}
