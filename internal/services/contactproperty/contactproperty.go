// Package contactproperty implements Resend contact properties: the
// resend_contact_property resource, the resend_contact_property and
// resend_contact_properties data sources and the resend_contact_property list
// resource.
package contactproperty

import (
	"context"
	"fmt"
	"regexp"

	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	typeString = tfx.ScalarString
	typeNumber = tfx.ScalarNumber
)

// keyPattern is what a contact property key must match.
const keyPattern = `^[A-Za-z0-9_]{1,50}$`

var keyRegexp = regexp.MustCompile(keyPattern)

// idPattern matches a contact property ID, a UUID. Keys cannot contain a
// hyphen, so a value is an ID or a key, never both.
var idPattern = regexp.MustCompile(`^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$`)

// fallbackValue converts the API's fallback (a JSON string or number) to a
// dynamic value for type typ, keeping prior when it means the same (see
// tfx.ScalarFromAPI). A fallback of the wrong kind is converted if it can be
// (a number string for a number property), otherwise null.
func fallbackValue(typ string, api any, prior types.Dynamic) types.Dynamic {
	var p attr.Value
	if !prior.IsNull() && !prior.IsUnknown() {
		p = prior.UnderlyingValue()
	}
	v := tfx.ScalarFromAPI(typ, api, p)
	if v == nil {
		return types.DynamicNull()
	}
	if v == p {
		return prior
	}
	return types.DynamicValue(v)
}

// fallbackRequest converts fallback_value to a string, float64 or nil (sent
// by the SDK as an explicit null).
func fallbackRequest(d types.Dynamic, diags *diag.Diagnostics) any {
	if d.IsNull() || d.IsUnknown() {
		return nil
	}
	if v, ok := tfx.ScalarToAPI(d.UnderlyingValue()); ok {
		return v
	}
	diags.AddAttributeError(path.Root("fallback_value"), "Invalid fallback value", "The fallback value must be a string or a number.")
	return nil
}

// listProperties returns every contact property in the account, newest first.
func listProperties(ctx context.Context, sdk *resend.Client) ([]resend.ContactProperty, error) {
	return tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.ContactProperty, bool, error) {
		resp, err := sdk.ContactProperties.ListWithOptions(ctx, opts)
		if err != nil {
			return nil, false, err
		}
		return resp.Data, resp.HasMore, nil
	}, func(p resend.ContactProperty) string { return p.Id })
}

// lookupID resolves an ID or key to an ID. A UUID is an ID; anything else is a
// key, found by listing. It returns "" when no property has the key.
func lookupID(ctx context.Context, sdk *resend.Client, idOrKey string) (string, error) {
	if idPattern.MatchString(idOrKey) {
		p, err := sdk.ContactProperties.GetWithContext(ctx, idOrKey)
		return p.Id, err
	}
	p, _, err := findByKey(ctx, sdk, idOrKey)
	return p.Id, err
}

// findByKey returns the contact property with key, and whether there is one.
func findByKey(ctx context.Context, sdk *resend.Client, key string) (resend.ContactProperty, bool, error) {
	props, err := listProperties(ctx, sdk)
	if err != nil {
		return resend.ContactProperty{}, false, err
	}
	for _, p := range props {
		if p.Key == key {
			return p, true, nil
		}
	}
	return resend.ContactProperty{}, false, nil
}

// fallbackValidator requires fallback_value to be a string or a number, and
// to match the type of the property.
type fallbackValidator struct{}

func (fallbackValidator) Description(context.Context) string {
	return "must be a string for a `string` property and a number for a `number` property"
}

func (v fallbackValidator) MarkdownDescription(ctx context.Context) string { return v.Description(ctx) }

func (fallbackValidator) ValidateDynamic(ctx context.Context, req validator.DynamicRequest, resp *validator.DynamicResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	var kind string
	switch v := req.ConfigValue.UnderlyingValue().(type) {
	case basetypes.StringValue:
		kind = typeString
		if v.IsUnknown() {
			return
		}
	case basetypes.NumberValue:
		kind = typeNumber
		if v.IsUnknown() {
			return
		}
	default:
		if req.ConfigValue.UnderlyingValue().IsUnknown() || req.ConfigValue.UnderlyingValue().IsNull() {
			return
		}
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid fallback value",
			fmt.Sprintf("Attribute %s must be a string or a number, got %s.", req.Path,
				tfx.DescribeKind(req.ConfigValue.UnderlyingValue())))
		return
	}
	var typ types.String
	resp.Diagnostics.Append(req.Config.GetAttribute(ctx, path.Root("type"), &typ)...)
	if resp.Diagnostics.HasError() || typ.IsNull() || typ.IsUnknown() {
		return
	}
	if typ.ValueString() != kind {
		resp.Diagnostics.AddAttributeError(req.Path, "Fallback value does not match the property type",
			fmt.Sprintf("The property has type %q, but its fallback_value is a %s. Use a %s.",
				typ.ValueString(), kind, typ.ValueString()))
	}
}
