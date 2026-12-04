// Package domain implements Resend domains: the resend_domain resource, the
// resend_domain and resend_domains data sources and the resend_domain list
// resource.
package domain

import (
	"context"
	"regexp"
	"strings"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	capabilityEnabled  = resend.DomainCapabilityStatusEnabled
	capabilityDisabled = resend.DomainCapabilityStatusDisabled

	// API defaults for settings the API does not return.
	defaultTLS        = resend.Opportunistic
	defaultReturnPath = "send"
)

var (
	regions     = []string{"us-east-1", "eu-west-1", "sa-east-1", "ap-northeast-1"}
	tlsOptions  = []string{resend.Opportunistic, resend.Enforced}
	capStatuses = []string{capabilityEnabled, capabilityDisabled}
	// domainStatuses are the statuses the SDK defines for a domain.
	domainStatuses = []string{
		resend.DomainStatusNotStarted, resend.DomainStatusPending, resend.DomainStatusVerified,
		resend.DomainStatusPartiallyVerified, resend.DomainStatusPartiallyFailed, resend.DomainStatusFailed,
	}
)

// regionValidators validate region in resend_domain and resend_domain_claim.
func regionValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(regions...)}
}

// trackingSubdomainValidators validate tracking_subdomain in resend_domain
// and resend_domain_claim.
func trackingSubdomainValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// returnPathPattern matches a subdomain name: dot-separated DNS labels of
// letters, digits and hyphens, each 1 to 63 characters and neither starting
// nor ending with a hyphen.
var returnPathPattern = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?(\.[A-Za-z0-9]([A-Za-z0-9-]{0,61}[A-Za-z0-9])?)*$`)

// returnPathValidators validate custom_return_path in resend_domain and
// resend_domain_claim. Resend validates it too; this catches typos at plan
// time.
func returnPathValidators() []validator.String {
	return []validator.String{stringvalidator.RegexMatches(returnPathPattern,
		"must be a subdomain name: dot-separated labels of letters, digits and hyphens, each at most 63 characters, "+
			"not starting or ending with a hyphen")}
}

var capabilitiesAttrTypes = map[string]attr.Type{
	"sending":   types.StringType,
	"receiving": types.StringType,
}

// capabilitiesValue converts the API's capabilities to an object value. Older
// responses have none; they get the API defaults (sending only).
func capabilitiesValue(c *resend.DomainCapabilities) types.Object {
	sending, receiving := capabilityEnabled, capabilityDisabled
	if c != nil {
		if c.Sending != "" {
			sending = c.Sending
		}
		if c.Receiving != "" {
			receiving = c.Receiving
		}
	}
	return types.ObjectValueMust(capabilitiesAttrTypes, map[string]attr.Value{
		"sending":   types.StringValue(sending),
		"receiving": types.StringValue(receiving),
	})
}

// capabilityFlags reports which capabilities a capabilities value enables. A
// null value means the API defaults (sending only); ok is false when the
// value, or either of its attributes, is unknown.
func capabilityFlags(caps types.Object) (sending, receiving, ok bool) {
	if caps.IsUnknown() {
		return false, false, false
	}
	if caps.IsNull() {
		return true, false, true
	}
	s, _ := caps.Attributes()["sending"].(types.String)
	r, _ := caps.Attributes()["receiving"].(types.String)
	if s.IsUnknown() || r.IsUnknown() {
		return false, false, false
	}
	return s.IsNull() || s.ValueString() == capabilityEnabled, r.ValueString() == capabilityEnabled, true
}

// capabilitiesWithDefaults returns configured capabilities with each omitted
// capability set to its default: sending enabled, receiving disabled. A null
// or unknown value, or an unknown capability, is returned as it is.
func capabilitiesWithDefaults(caps types.Object) types.Object {
	if caps.IsNull() || caps.IsUnknown() {
		return caps
	}
	defaults := map[string]string{"sending": capabilityEnabled, "receiving": capabilityDisabled}
	attrs := make(map[string]attr.Value, len(defaults))
	for k, def := range defaults {
		v, _ := caps.Attributes()[k].(types.String)
		if v.IsNull() {
			v = types.StringValue(def)
		}
		attrs[k] = v
	}
	return types.ObjectValueMust(capabilitiesAttrTypes, attrs)
}

// capabilitiesRequest converts a known, non-null capabilities value to the
// API's form; it returns nil otherwise.
func capabilitiesRequest(caps types.Object) *resend.DomainCapabilities {
	if caps.IsNull() || caps.IsUnknown() {
		return nil
	}
	s, _ := caps.Attributes()["sending"].(types.String)
	r, _ := caps.Attributes()["receiving"].(types.String)
	return &resend.DomainCapabilities{Sending: s.ValueString(), Receiving: r.ValueString()}
}

// listDomains returns up to max domains in the account; max <= 0 means all.
// List items carry no records or tracking_subdomain; get a domain for those.
func listDomains(ctx context.Context, x *resendx.Client, max int) ([]resendx.Domain, error) {
	return tfx.ListUpTo(ctx, max, x.ListDomains, func(d resendx.Domain) string { return d.Id })
}

// findDomainByName returns the domain whose name matches, ignoring case. ok
// is false when there is none.
func findDomainByName(ctx context.Context, x *resendx.Client, name string) (d resendx.Domain, ok bool, err error) {
	domains, err := listDomains(ctx, x, 0)
	if err != nil {
		return resendx.Domain{}, false, err
	}
	for _, d := range domains {
		if strings.EqualFold(d.Name, name) {
			return d, true, nil
		}
	}
	return resendx.Domain{}, false, nil
}

// boolOrNull is a tracking flag from the API, null when the response left it
// out (see resendx.Domain).
func boolOrNull(b *bool) types.Bool {
	if b == nil {
		return types.BoolNull()
	}
	return types.BoolValue(*b)
}
