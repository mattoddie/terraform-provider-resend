package tfx

import (
	"context"
	"fmt"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/resendx"
)

// ImportIDOrIdentity implements ImportState for resources with a single id,
// setting both the "id" state and identity attributes:
//
//   - req.ID (terraform import, or import block with id): a non-nil lookup
//     maps it to the resource id, so a natural key such as a domain name can
//     be imported; it must return an id unchanged. Nil lookup means it is
//     the id.
//   - req.Identity (import block with identity, req.ID empty): its id is used
//     as is.
func ImportIDOrIdentity(
	ctx context.Context,
	req resource.ImportStateRequest,
	resp *resource.ImportStateResponse,
	lookup func(ctx context.Context, idOrNaturalKey string) (id string, err error),
) {
	idPath := path.Root("id")

	if req.ID == "" {
		if req.Identity == nil {
			resp.Diagnostics.AddError("Missing import identifier",
				"Neither an import ID nor an identity was supplied.")
			return
		}
		// Identity import: passes identity "id" through to state.
		resource.ImportStatePassthroughWithIdentity(ctx, idPath, idPath, req, resp)
		if resp.Diagnostics.HasError() {
			return
		}
		var id types.String
		resp.Diagnostics.Append(req.Identity.GetAttribute(ctx, idPath, &id)...)
		if resp.Diagnostics.HasError() {
			return
		}
		SetIdentityID(ctx, resp.Identity, id.ValueString(), &resp.Diagnostics)
		return
	}

	id := req.ID
	if lookup != nil {
		resolved, err := lookup(ctx, req.ID)
		switch {
		case resendx.IsNotFound(err):
			resp.Diagnostics.AddError("Importing "+req.ID+": not found",
				fmt.Sprintf("No Resend resource was found for %q.", req.ID))
			return
		case err != nil:
			AddError(&resp.Diagnostics, "Importing "+req.ID, err)
			return
		case resolved == "":
			resp.Diagnostics.AddError("Importing "+req.ID+": not found",
				fmt.Sprintf("No Resend resource was found for %q.", req.ID))
			return
		}
		id = resolved
	}
	resp.Diagnostics.Append(resp.State.SetAttribute(ctx, idPath, id)...)
	SetIdentityID(ctx, resp.Identity, id, &resp.Diagnostics)
}
