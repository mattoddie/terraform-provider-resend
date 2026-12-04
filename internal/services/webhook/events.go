package webhook

import (
	"context"
	"fmt"
	"slices"

	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"
)

// KnownEvents lists the webhook event names from the Resend SDK's constants.
// Unknown events are still sent as given; the API decides.
var KnownEvents = []string{
	// Email events.
	resend.EventEmailSent,
	resend.EventEmailDelivered,
	resend.EventEmailDeliveryDelayed,
	resend.EventEmailComplained,
	resend.EventEmailBounced,
	resend.EventEmailOpened,
	resend.EventEmailClicked,
	resend.EventEmailReceived,
	resend.EventEmailFailed,
	resend.EventEmailScheduled,
	resend.EventEmailSuppressed,

	// Contact events.
	resend.EventContactCreated,
	resend.EventContactUpdated,
	resend.EventContactDeleted,
	resend.EventContactTopicsUpdated,

	// Domain events.
	resend.EventDomainCreated,
	resend.EventDomainUpdated,
	resend.EventDomainDeleted,

	// Suppression events.
	resend.EventSuppressionAdded,
	resend.EventSuppressionRemoved,

	// Topic events.
	resend.EventTopicCreated,
	resend.EventTopicUpdated,
	resend.EventTopicDeleted,

	// Inbox events.
	resend.EventInboxCreated,
	resend.EventInboxUpdated,
	resend.EventInboxDeleted,
	resend.EventInboxThreadCreated,
	resend.EventInboxEmailReceived,
	resend.EventInboxEmailSent,
	resend.EventInboxThreadFolderUpdated,
	resend.EventInboxThreadAssigned,
	resend.EventInboxThreadUnassigned,
	resend.EventInboxThreadLabelsUpdated,
	resend.EventInboxDraftCreated,
	resend.EventInboxDraftUpdated,
	resend.EventInboxDraftSent,
	resend.EventInboxDraftDeleted,
}

// KnownEventsValidator warns about each event name outside KnownEvents.
func KnownEventsValidator() validator.Set { return knownEventsValidator{} }

type knownEventsValidator struct{}

func (knownEventsValidator) Description(context.Context) string {
	return "warns about event names this provider version does not know"
}

func (v knownEventsValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (knownEventsValidator) ValidateSet(ctx context.Context, req validator.SetRequest, resp *validator.SetResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var events []types.String
	resp.Diagnostics.Append(req.ConfigValue.ElementsAs(ctx, &events, false)...)
	if resp.Diagnostics.HasError() {
		return
	}
	var unknown []string
	for _, e := range events {
		if e.IsNull() || e.IsUnknown() || slices.Contains(KnownEvents, e.ValueString()) {
			continue
		}
		unknown = append(unknown, e.ValueString())
	}
	slices.Sort(unknown)
	for _, name := range unknown {
		resp.Diagnostics.AddAttributeWarning(req.Path, "Unknown webhook event",
			fmt.Sprintf("%s is not a webhook event this provider version knows; it will be sent as-is", name))
	}
}
