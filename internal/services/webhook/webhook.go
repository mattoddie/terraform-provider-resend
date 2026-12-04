// Package webhook implements the resend_webhook resource, data source, list
// resource and ephemeral resource, resend_webhooks, the resend_webhook_event
// and resend_webhook_events data sources and the resend_webhook_event_replay
// action.
package webhook

import (
	"context"
	"fmt"
	"net/url"

	"github.com/hashicorp/terraform-plugin-framework-validators/setvalidator"
	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	statusEnabled  = "enabled"
	statusDisabled = "disabled"
)

// hook is a webhook as GET and list return it. SigningSecret is empty for a
// list item, which does not carry it.
type hook struct {
	ID            string
	CreatedAt     string
	Status        string
	Endpoint      string
	Events        []string
	SigningSecret string
}

func hookFromWebhook(h *resend.Webhook) hook {
	return hook{
		ID: h.Id, CreatedAt: h.CreatedAt, Status: h.Status, Endpoint: h.Endpoint, Events: h.Events,
		SigningSecret: h.SigningSecret,
	}
}

func hookFromList(h resend.WebhookInList) hook {
	return hook{ID: h.Id, CreatedAt: h.CreatedAt, Status: h.Status, Endpoint: h.Endpoint, Events: h.Events}
}

// enabled maps the status. An unknown status warns and counts as disabled,
// so a new API status does not break refresh.
func (h hook) enabled(diags *diag.Diagnostics) types.Bool {
	switch h.Status {
	case statusEnabled:
		return types.BoolValue(true)
	case statusDisabled:
	default:
		diags.AddWarning("Unexpected webhook status",
			fmt.Sprintf("Resend reports the status %q for webhook %s, not %q or %q. The provider treats it as not enabled.",
				h.Status, h.ID, statusEnabled, statusDisabled))
	}
	return types.BoolValue(false)
}

// eventsSet returns the events as a set of strings.
func eventsSet(events []string) types.Set {
	elems := make([]types.String, len(events))
	for i, e := range events {
		elems[i] = types.StringValue(e)
	}
	s, _ := types.SetValueFrom(context.Background(), types.StringType, elems) // Strings always convert.
	return s
}

// status returns the API status for the enabled attribute.
func status(enabled bool) string {
	if enabled {
		return statusEnabled
	}
	return statusDisabled
}

// listWebhooks returns every webhook in the account, newest first.
func listWebhooks(ctx context.Context, sdk *resend.Client) ([]resend.WebhookInList, error) {
	return tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.WebhookInList, bool, error) {
		resp, err := sdk.Webhooks.ListWithOptions(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(h resend.WebhookInList) string { return h.Id })
}

// endpointValidators validate endpoint in the resource.
func endpointValidators() []validator.String {
	return []validator.String{httpsURLValidator{}}
}

// eventsValidators validate events in the resource.
func eventsValidators() []validator.Set {
	return []validator.Set{
		setvalidator.SizeAtLeast(1),
		setvalidator.ValueStringsAre(stringvalidator.LengthAtLeast(1)),
		KnownEventsValidator(),
	}
}

// httpsURLValidator requires an absolute https URL with a host.
type httpsURLValidator struct{}

func (httpsURLValidator) Description(context.Context) string { return "must be an https URL" }

func (v httpsURLValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (httpsURLValidator) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	u, err := url.Parse(req.ConfigValue.ValueString())
	switch {
	case err != nil:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid webhook endpoint",
			fmt.Sprintf("Attribute %s must be an https URL, got %q: %s", req.Path, req.ConfigValue.ValueString(), err))
	case u.Scheme != "https":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid webhook endpoint",
			fmt.Sprintf("Attribute %s must be an https URL, got %q.", req.Path, req.ConfigValue.ValueString()))
	case u.Hostname() == "":
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid webhook endpoint",
			fmt.Sprintf("Attribute %s must include a host, got %q.", req.Path, req.ConfigValue.ValueString()))
	}
}
