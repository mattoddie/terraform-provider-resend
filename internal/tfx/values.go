package tfx

import (
	"context"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
)

// StringOrNull returns a null string for "", which the Resend API uses for
// unset values, and a known string otherwise.
func StringOrNull(s string) types.String {
	if s == "" {
		return types.StringNull()
	}
	return types.StringValue(s)
}

// KnownBoolPointer returns nil for a null or unknown bool, so the API applies
// its default. The framework's ValueBoolPointer gives false for unknown.
func KnownBoolPointer(b types.Bool) *bool {
	if b.IsNull() || b.IsUnknown() {
		return nil
	}
	v := b.ValueBool()
	return &v
}

// FullyKnown reports whether a map and each of its elements are known.
func FullyKnown(m types.Map) bool {
	if m.IsUnknown() {
		return false
	}
	for _, e := range m.Elements() {
		if e.IsUnknown() {
			return false
		}
	}
	return true
}

// SetIdentityID sets a resource identity's "id" (see IDIdentitySchema). It is
// a no-op for a nil identity, which only happens without an identity schema.
func SetIdentityID(ctx context.Context, identity *tfsdk.ResourceIdentity, id string, diags *diag.Diagnostics) {
	if identity == nil {
		return
	}
	diags.Append(identity.SetAttribute(ctx, path.Root("id"), id)...)
}

// RemoveResource removes a missing object from state in Read, first setting
// its id identity. Terraform before 1.12 sends no identity, and the framework
// rejects a null identity even on removal ("Missing Resource Identity After
// Read"), which would break refreshes and imports of deleted objects.
// Resources with a composite identity set it themselves instead.
func RemoveResource(ctx context.Context, resp *resource.ReadResponse, id string) {
	SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
	resp.State.RemoveResource(ctx)
}

// SaveCreated saves a new object's state and id identity. Create defers it
// once the object exists,
//
//	defer tfx.SaveCreated(ctx, resp, &state, id)
//
// so a failed read-back taints the resource with the right id rather than
// losing track of it.
func SaveCreated(ctx context.Context, resp *resource.CreateResponse, state any, id string) {
	resp.Diagnostics.Append(resp.State.Set(ctx, state)...)
	SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}
