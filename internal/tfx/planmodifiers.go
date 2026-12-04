package tfx

import (
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/planmodifier"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema/stringplanmodifier"
)

// UseNonNullStateForUnknownString keeps a non-null prior state value for a
// computed string unknown in the plan (id, created_at).
func UseNonNullStateForUnknownString() planmodifier.String {
	return stringplanmodifier.UseNonNullStateForUnknown()
}
