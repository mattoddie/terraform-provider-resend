// Package event implements Resend events, which start and resume automations:
// the resend_event resource, data source and list resource, resend_events and
// the resend_event_send action.
package event

import (
	"context"
	"fmt"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// reservedPrefix starts Resend's own event names, which cannot be defined.
const reservedPrefix = "resend:"

// schemaTypes are the property types an event schema may use.
var schemaTypes = []string{
	resend.EventSchemaTypeString, resend.EventSchemaTypeNumber, resend.EventSchemaTypeBoolean, resend.EventSchemaTypeDate,
}

// eventModel is the model of the resend_event resource and data source.
type eventModel struct {
	ID        types.String `tfsdk:"id"`
	Name      types.String `tfsdk:"name"`
	Schema    types.Map    `tfsdk:"schema"`
	CreatedAt types.String `tfsdk:"created_at"`
}

// setFromAPI copies what the API returns for an event.
func (m *eventModel) setFromAPI(e resend.Event) {
	m.ID = types.StringValue(e.Id)
	m.Name = types.StringValue(e.Name)
	m.Schema = schemaValue(e.Schema)
	m.CreatedAt = types.StringValue(e.CreatedAt)
}

// schemaValue maps an event's schema to a map; none (null or empty) is null.
func schemaValue(api map[string]string) types.Map {
	if len(api) == 0 {
		return types.MapNull(types.StringType)
	}
	elems := make(map[string]attr.Value, len(api))
	for k, v := range api {
		elems[k] = types.StringValue(v)
	}
	return types.MapValueMust(types.StringType, elems)
}

// schemaMap returns the property types of a schema map; null is nil.
func schemaMap(ctx context.Context, m types.Map, diags *diag.Diagnostics) map[string]string {
	if m.IsNull() || m.IsUnknown() {
		return nil
	}
	out := map[string]string{}
	diags.Append(m.ElementsAs(ctx, &out, false)...)
	return out
}

// listEvents returns up to max events, newest first; max <= 0 means all.
func listEvents(ctx context.Context, c *clients.Clients, max int) ([]resend.EventSummary, error) {
	return tfx.ListUpTo(ctx, max, func(ctx context.Context, opts *resend.ListOptions) ([]resend.EventSummary, bool, error) {
		resp, err := c.SDK.Events.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(e resend.EventSummary) string { return e.Id })
}

// notReserved rejects event names in Resend's own namespace.
type notReserved struct{}

func (notReserved) Description(context.Context) string {
	return fmt.Sprintf("must not start with %q, which Resend reserves for its own events", reservedPrefix)
}

func (v notReserved) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (notReserved) ValidateString(_ context.Context, req validator.StringRequest, resp *validator.StringResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	if strings.HasPrefix(req.ConfigValue.ValueString(), reservedPrefix) {
		resp.Diagnostics.AddAttributeError(req.Path, "Reserved event name",
			fmt.Sprintf("Attribute %s must not start with %q: Resend reserves that prefix for its own events.", req.Path, reservedPrefix))
	}
}
