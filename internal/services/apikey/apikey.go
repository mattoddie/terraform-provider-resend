// Package apikey implements Resend API keys: the resend_api_key resource,
// the resend_api_key and resend_api_keys data sources, the resend_api_key
// list resource and the resend_api_key ephemeral resource.
package apikey

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework-validators/stringvalidator"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/schema/validator"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

const (
	permissionFull    = "full_access"
	permissionSending = "sending_access"
)

// nameValidators validate name in the resource and the ephemeral resource.
func nameValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

// domainIDValidators validate domain_id in the resource and the ephemeral
// resource.
func domainIDValidators() []validator.String {
	return []validator.String{stringvalidator.LengthAtLeast(1)}
}

var permissions = []string{permissionFull, permissionSending}

// permissionValidators validate permission in the resource and the ephemeral
// resource.
func permissionValidators() []validator.String {
	return []validator.String{stringvalidator.OneOf(permissions...)}
}

// listAPIKeys returns every API key in the account. The API has no endpoint
// for one key, so every lookup lists them all.
func listAPIKeys(ctx context.Context, sdk *resend.Client) ([]resend.ApiKey, error) {
	return tfx.ListAll(ctx, func(ctx context.Context, opts *resend.ListOptions) ([]resend.ApiKey, bool, error) {
		resp, err := sdk.ApiKeys.ListWithOptions(ctx, opts)
		return resp.Data, resp.HasMore, err
	}, func(k resend.ApiKey) string { return k.Id })
}

// findAPIKey returns the key with the given id; ok is false when there is
// none.
func findAPIKey(ctx context.Context, sdk *resend.Client, id string) (k resend.ApiKey, ok bool, err error) {
	keys, err := listAPIKeys(ctx, sdk)
	if err != nil {
		return resend.ApiKey{}, false, err
	}
	for _, k := range keys {
		if k.Id == id {
			return k, true, nil
		}
	}
	return resend.ApiKey{}, false, nil
}

// lastUsedAt converts the API's last_used_at, null for a key never used.
func lastUsedAt(k resend.ApiKey) types.String {
	if k.LastUsedAt == nil {
		return types.StringNull()
	}
	return types.StringValue(*k.LastUsedAt)
}

// validateDomainID reports an error at p when domain_id is set and permission
// is not sending_access; an omitted permission is full_access. It does
// nothing while permission is unknown.
func validateDomainID(domainID, permission types.String, p path.Path, diags *diag.Diagnostics) {
	if domainID.IsNull() || permission.IsUnknown() {
		return
	}
	if permission.IsNull() || permission.ValueString() != permissionSending {
		diags.AddAttributeError(p, "domain_id needs sending_access",
			`domain_id can only be set when permission is "sending_access"; `+
				"an omitted permission is full_access, which cannot be restricted to a domain.")
	}
}
