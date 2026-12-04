package tfx_test

import (
	"context"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

type createdModel struct {
	ID   types.String `tfsdk:"id"`
	Name types.String `tfsdk:"name"`
}

// TestSaveCreated checks that a deferred SaveCreated saves the state as it
// is when Create returns, and the id identity.
func TestSaveCreated(t *testing.T) {
	ctx := context.Background()
	s := rschema.Schema{Attributes: map[string]rschema.Attribute{
		"id":   rschema.StringAttribute{Computed: true},
		"name": rschema.StringAttribute{Optional: true},
	}}
	is := tfx.IDIdentitySchema("The ID.")
	resp := &resource.CreateResponse{
		State:    tfsdk.State{Schema: s, Raw: tftypes.NewValue(s.Type().TerraformType(ctx), nil)},
		Identity: &tfsdk.ResourceIdentity{Schema: is, Raw: tftypes.NewValue(is.Type().TerraformType(ctx), nil)},
	}
	func() {
		state := createdModel{ID: types.StringValue("x1"), Name: types.StringNull()}
		defer tfx.SaveCreated(ctx, resp, &state, "x1")
		state.Name = types.StringValue("read back")
	}()
	var got createdModel
	resp.Diagnostics.Append(resp.State.Get(ctx, &got)...)
	var id types.String
	resp.Diagnostics.Append(resp.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
	if got.ID.ValueString() != "x1" || got.Name.ValueString() != "read back" || id.ValueString() != "x1" {
		t.Errorf("state %+v, identity %v", got, id)
	}

	// Without an identity (older Terraform), only the state is saved.
	resp.Identity = nil
	tfx.SaveCreated(ctx, resp, &createdModel{ID: types.StringValue("x2"), Name: types.StringNull()}, "x2")
	if resp.Diagnostics.HasError() {
		t.Fatal(resp.Diagnostics)
	}
}
