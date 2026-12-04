// Package tfx holds Terraform Plugin Framework helpers shared across services.
package tfx

import (
	"github.com/hashicorp/terraform-plugin-framework/diag"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// AddError adds a diagnostic for err, with the summary prefixed by action
// (for example "Creating domain").
func AddError(diags *diag.Diagnostics, action string, err error) {
	summary, detail := resendx.Describe(err)
	diags.AddError(action+": "+summary, detail)
}
