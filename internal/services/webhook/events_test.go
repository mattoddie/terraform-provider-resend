package webhook_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/services/webhook"
)

func TestKnownEvents(t *testing.T) {
	for _, e := range []string{resend.EventEmailSent, resend.EventEmailBounced, resend.EventDomainCreated,
		resend.EventContactCreated, resend.EventTopicDeleted, resend.EventSuppressionAdded, resend.EventInboxThreadCreated} {
		if !slices.Contains(webhook.KnownEvents, e) {
			t.Errorf("KnownEvents lacks %s", e)
		}
	}
	seen := map[string]bool{}
	for _, e := range webhook.KnownEvents {
		if seen[e] {
			t.Errorf("KnownEvents lists %s twice", e)
		}
		seen[e] = true
	}
}

func TestKnownEventsValidator(t *testing.T) {
	set, _ := types.SetValueFrom(context.Background(), types.StringType, []string{"email.sent", "email.invented", "other.thing"})
	resp := &validator.SetResponse{}
	webhook.KnownEventsValidator().ValidateSet(context.Background(),
		validator.SetRequest{Path: path.Root("events"), ConfigValue: set}, resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("unknown events must not be errors: %v", resp.Diagnostics)
	}
	warnings := resp.Diagnostics.Warnings()
	if len(warnings) != 2 {
		t.Fatalf("warnings = %v, want one per unknown event", warnings)
	}
	var details []string
	for _, w := range warnings {
		details = append(details, w.Detail())
	}
	joined := strings.Join(details, "\n")
	for _, want := range []string{
		"email.invented is not a webhook event this provider version knows; it will be sent as-is",
		"other.thing is not a webhook event this provider version knows; it will be sent as-is",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("warnings lack %q: %s", want, joined)
		}
	}

	known, _ := types.SetValueFrom(context.Background(), types.StringType, []string{"email.sent"})
	resp = &validator.SetResponse{}
	webhook.KnownEventsValidator().ValidateSet(context.Background(),
		validator.SetRequest{Path: path.Root("events"), ConfigValue: known}, resp)
	if len(resp.Diagnostics) != 0 {
		t.Errorf("known events produced diagnostics: %v", resp.Diagnostics)
	}
}
