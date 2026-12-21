// Package contact implements Resend contacts and their associations: the
// resend_contact, resend_contact_segment and resend_contact_topic_subscription
// resources, the resend_contact, resend_contacts and resend_contact_imports
// data sources, list
// resources of all three and the resend_contact_import action.
package contact

import (
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-framework/types/basetypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

// emailPattern is a loose check that a value is an email address; Resend
// validates it properly.
const emailPattern = `^[^@\s]+@[^@\s]+$`

// propertiesValue flattens the API's {key: {value, type}} properties to an
// object of strings and numbers (booleans, which only an import can set, stay
// booleans), leaving out null values. Values in prior (plan or state) that
// mean the same are kept as written, and a map stays a map.
//
// Unless all is true, only prior's keys are read: the resource ignores
// properties it was not given (set elsewhere, or fallback values). A null
// prior stays null. all is for data sources, list results and the first read
// after an import.
func propertiesValue(api map[string]resend.ContactPropertyValue, prior types.Dynamic, all bool) types.Dynamic {
	priorElems, priorMap := dynamicElements(prior)
	if !all && priorElems == nil {
		return types.DynamicNull()
	}
	elems := map[string]attr.Value{}
	for k, pv := range api {
		if pv.Value == nil {
			continue
		}
		if _, managed := priorElems[k]; !all && !managed {
			continue
		}
		if v := propertyValue(pv, priorElems[k]); v != nil {
			elems[k] = v
		}
	}
	if len(elems) == 0 {
		if priorElems != nil && len(priorElems) == 0 {
			// An empty object or map in the configuration stays empty.
			return prior
		}
		return types.DynamicNull()
	}
	if priorMap != nil {
		elemType := priorMap.ElementType(context.Background())
		same := true
		for _, v := range elems {
			same = same && v.Type(context.Background()).Equal(elemType)
		}
		if same {
			return types.DynamicValue(types.MapValueMust(elemType, elems))
		}
	}
	attrTypes := make(map[string]attr.Type, len(elems))
	for k, v := range elems {
		attrTypes[k] = v.Type(context.Background())
	}
	return types.DynamicValue(types.ObjectValueMust(attrTypes, elems))
}

// propertyValue converts one property the API returns. A prior string or
// number that means the same is kept, even if the property has the other
// type; otherwise the property's type decides.
func propertyValue(pv resend.ContactPropertyValue, prior attr.Value) attr.Value {
	if b, ok := pv.Value.(bool); ok {
		return types.BoolValue(b)
	}
	var priorKind string
	switch prior.(type) {
	case basetypes.StringValue:
		priorKind = tfx.ScalarString
	case basetypes.NumberValue:
		priorKind = tfx.ScalarNumber
	}
	if priorKind != "" {
		if v := tfx.ScalarFromAPI(priorKind, pv.Value, prior); v != nil && v.Equal(prior) {
			return prior
		}
	}
	kind := tfx.ScalarString
	if pv.Type == tfx.ScalarNumber {
		kind = tfx.ScalarNumber
	}
	return tfx.ScalarFromAPI(kind, pv.Value, prior)
}

// dynamicElements returns the elements of a known object or map in a dynamic
// value (nil otherwise), and the map itself when it is one.
func dynamicElements(d types.Dynamic) (map[string]attr.Value, *basetypes.MapValue) {
	if d.IsNull() || d.IsUnknown() {
		return nil, nil
	}
	switch v := d.UnderlyingValue().(type) {
	case basetypes.ObjectValue:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.Attributes(), nil
	case basetypes.MapValue:
		if v.IsNull() || v.IsUnknown() {
			return nil, nil
		}
		return v.Elements(), &v
	}
	return nil, nil
}

// propertiesRequest maps planned properties to strings or float64s for the
// API. Keys in prior (the state) missing from a known plan map to nil,
// removing them. A null plan leaves every property alone: an unset
// attribute manages none, even when prior holds every property after an
// import.
func propertiesRequest(plan, prior types.Dynamic, diags *diag.Diagnostics) map[string]any {
	out := map[string]any{}
	if plan.IsNull() {
		return out
	}
	priorElems, _ := dynamicElements(prior)
	for k := range priorElems {
		out[k] = nil
	}
	planElems, _ := dynamicElements(plan)
	for k, v := range planElems {
		val, ok := tfx.ScalarToAPI(v)
		if !ok {
			diags.AddAttributeError(path.Root("properties"), "Invalid property value",
				fmt.Sprintf("Property %q must be a string or a number.", k))
			continue
		}
		out[k] = val
	}
	return out
}

// propertiesValidator requires properties to be an object (or map) whose
// values are strings or numbers.
type propertiesValidator struct{}

func (propertiesValidator) Description(context.Context) string {
	return "must be an object whose values are strings or numbers"
}

func (v propertiesValidator) MarkdownDescription(ctx context.Context) string {
	return v.Description(ctx)
}

func (propertiesValidator) ValidateDynamic(_ context.Context, req validator.DynamicRequest, resp *validator.DynamicResponse) {
	if req.ConfigValue.IsNull() || req.ConfigValue.IsUnknown() {
		return
	}
	u := req.ConfigValue.UnderlyingValue()
	if u.IsUnknown() {
		return
	}
	var elems map[string]attr.Value
	switch v := u.(type) {
	case basetypes.ObjectValue:
		elems = v.Attributes()
	case basetypes.MapValue:
		elems = v.Elements()
	default:
		resp.Diagnostics.AddAttributeError(req.Path, "Invalid properties",
			fmt.Sprintf("Attribute %s must be an object of property keys to values, got %s.", req.Path, tfx.DescribeKind(u)))
		return
	}
	for k, e := range elems {
		if e.IsUnknown() {
			continue
		}
		got := "null"
		if !e.IsNull() {
			switch e.(type) {
			case basetypes.StringValue, basetypes.NumberValue:
				continue
			}
			got = tfx.DescribeKind(e)
		}
		resp.Diagnostics.AddAttributeError(req.Path.AtMapKey(k), "Invalid property value",
			fmt.Sprintf("Property %q must be a string or a number, got %s.", k, got))
	}
}

// listContacts returns the contacts in the account, or in a segment when
// segmentID is not empty, newest first: all of them, or the first maxItems
// when it is positive. List items carry no properties.
func listContacts(ctx context.Context, sdk *resend.Client, segmentID string, maxItems int) ([]resend.Contact, error) {
	return tfx.ListUpTo(ctx, maxItems, func(ctx context.Context, opts *resend.ListOptions) ([]resend.Contact, bool, error) {
		resp, err := sdk.Contacts.ListWithContext(ctx, &resend.ListContactsOptions{
			SegmentId: url.PathEscape(segmentID), Limit: opts.Limit, After: opts.After,
		})
		return resp.Data, resp.HasMore, err
	}, func(c resend.Contact) string { return c.Id })
}

// contactID resolves a contact ID or email to an ID. A value with an @ is
// looked up through the API; anything else is returned as is.
func contactID(ctx context.Context, sdk *resend.Client, idOrEmail string) (string, error) {
	if !strings.Contains(idOrEmail, "@") {
		return idOrEmail, nil
	}
	c, err := sdk.Contacts.GetWithContext(ctx, &resend.GetContactOptions{Id: idOrEmail})
	return c.Id, err
}

// pairIdentitySchema is the identity of a contact association: contact_id
// and the other object's ID attribute, described by otherDescription.
func pairIdentitySchema(other, otherDescription string) identityschema.Schema {
	return identityschema.Schema{
		Attributes: map[string]identityschema.Attribute{
			"contact_id": identityschema.StringAttribute{RequiredForImport: true, Description: "The ID of the contact."},
			other:        identityschema.StringAttribute{RequiredForImport: true, Description: otherDescription},
		},
	}
}

// pairID is the id attribute of an association: "<contact_id>/<other id>".
func pairID(contactID, otherID string) string { return contactID + "/" + otherID }

// setPairIdentity sets an association's identity; a nil identity (Terraform
// without identity support) is a no-op.
func setPairIdentity(ctx context.Context, identity *tfsdk.ResourceIdentity, other, contactID, otherID string, diags *diag.Diagnostics) {
	if identity == nil {
		return
	}
	diags.Append(identity.SetAttribute(ctx, path.Root("contact_id"), contactID)...)
	diags.Append(identity.SetAttribute(ctx, path.Root(other), otherID)...)
}

// removePair removes an association that no longer exists from state in
// Read, setting its identity first (see tfx.RemoveResource).
func removePair(ctx context.Context, resp *resource.ReadResponse, other, contactID, otherID string) {
	setPairIdentity(ctx, resp.Identity, other, contactID, otherID, &resp.Diagnostics)
	resp.State.RemoveResource(ctx)
}

// importPair implements ImportState for a contact association from
// "<contact id or email>/<other id>" or an identity; other names the other
// ID attribute. Read then checks that the association exists.
func importPair(ctx context.Context, req resource.ImportStateRequest, resp *resource.ImportStateResponse, sdk *resend.Client, other string) {
	var cid, oid string
	if req.ID == "" {
		if req.Identity == nil {
			resp.Diagnostics.AddError("Missing import identifier", "Neither an import ID nor an identity was supplied.")
			return
		}
		var c, o types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root("contact_id"), &c)...)
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, path.Root(other), &o)...)
		if resp.Diagnostics.HasError() {
			return
		}
		cid, oid = c.ValueString(), o.ValueString()
	} else {
		parts := strings.Split(req.ID, "/")
		if len(parts) != 2 || parts[0] == "" || parts[1] == "" {
			resp.Diagnostics.AddError("Invalid import ID",
				fmt.Sprintf("Expected <contact_id>/<%s> (the contact can also be given by email), got %q.", other, req.ID))
			return
		}
		id, err := contactID(ctx, sdk, parts[0])
		if err != nil {
			tfx.AddError(&resp.Diagnostics, "Importing "+req.ID, err)
			return
		}
		cid, oid = id, parts[1]
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("id"), pairID(cid, oid))...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root("contact_id"), cid)...)
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, path.Root(other), oid)...)
	setPairIdentity(ctx, resp.Identity, other, cid, oid, &resp.Diagnostics)
}

// contactIDValidators require a contact ID, not an email address. The API
// accepts either, but importing the association resolves an email to the ID,
// which would then differ from the configuration and force a replacement.
func contactIDValidators() []validator.String {
	return []validator.String{
		stringvalidator.LengthAtLeast(1),
		stringvalidator.RegexMatches(regexp.MustCompile(`^[^@]*$`),
			"must be the contact's ID, such as resend_contact.example.id, not its email address"),
	}
}
