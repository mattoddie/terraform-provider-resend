package provider_test

import (
	"context"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-go/tfprotov6"
	"github.com/hashicorp/terraform-plugin-go/tftypes"

	"github.com/mattoddie/terraform-provider-resend/internal/acctest"
)

// TestReadGoneWithoutIdentity reads a missing object for every resource with
// an identity, without sending one, as Terraform before 1.12 does. The
// framework rejects a null identity from Read even when the resource is
// removed, so Read must still set one, or refreshes and imports of deleted
// objects fail with "Missing Resource Identity After Read".
func TestReadGoneWithoutIdentity(t *testing.T) {
	acctest.SkipIfReal(t, "reads objects that only the fake can promise are missing")
	ctx := context.Background()
	server, err := acctest.ProtoV6ProviderFactories["resend"]()
	if err != nil {
		t.Fatal(err)
	}
	schemas, err := server.GetProviderSchema(ctx, &tfprotov6.GetProviderSchemaRequest{})
	if err != nil {
		t.Fatal(err)
	}
	identities, err := server.GetResourceIdentitySchemas(ctx, &tfprotov6.GetResourceIdentitySchemasRequest{})
	if err != nil {
		t.Fatal(err)
	}
	providerConfig := nullAttributes(t, schemas.Provider)
	configured, err := server.ConfigureProvider(ctx, &tfprotov6.ConfigureProviderRequest{Config: &providerConfig})
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range configured.Diagnostics {
		t.Fatalf("configuring the provider: %s: %s", d.Summary, d.Detail)
	}

	if len(identities.IdentitySchemas) == 0 {
		t.Fatal("no resource has an identity schema")
	}
	for typeName := range identities.IdentitySchemas {
		t.Run(typeName, func(t *testing.T) {
			state := missingObjectState(t, schemas.ResourceSchemas[typeName])
			resp, err := server.ReadResource(ctx, &tfprotov6.ReadResourceRequest{TypeName: typeName, CurrentState: &state})
			if err != nil {
				t.Fatal(err)
			}
			for _, d := range resp.Diagnostics {
				t.Errorf("%s: %s: %s", d.Severity, d.Summary, d.Detail)
			}
			if resp.NewState == nil {
				t.Fatal("no new state")
			}
			v, err := resp.NewState.Unmarshal(schemas.ResourceSchemas[typeName].ValueType())
			if err != nil {
				t.Fatal(err)
			}
			if !v.IsNull() {
				t.Errorf("the missing object was not removed from state: %s", v)
			}
		})
	}
}

// missingObjectState is a state whose id and *_id attributes name a missing
// object; everything else is null.
func missingObjectState(t *testing.T, s *tfprotov6.Schema) tfprotov6.DynamicValue {
	t.Helper()
	return objectValue(t, s, tftypes.NewValue(tftypes.String, "tfacc-missing"))
}

// nullAttributes is an object of the schema with every attribute null.
func nullAttributes(t *testing.T, s *tfprotov6.Schema) tfprotov6.DynamicValue {
	t.Helper()
	return objectValue(t, s, tftypes.NewValue(tftypes.String, nil))
}

// objectValue is an object of the schema with top-level id and *_id strings
// set to id and everything else null.
func objectValue(t *testing.T, s *tfprotov6.Schema, id tftypes.Value) tfprotov6.DynamicValue {
	t.Helper()
	typ := s.ValueType().(tftypes.Object)
	vals := map[string]tftypes.Value{}
	for name, at := range typ.AttributeTypes {
		if at.Equal(tftypes.String) && (name == "id" || strings.HasSuffix(name, "_id")) {
			vals[name] = id
		} else {
			vals[name] = tftypes.NewValue(at, nil)
		}
	}
	dv, err := tfprotov6.NewDynamicValue(typ, tftypes.NewValue(typ, vals))
	if err != nil {
		t.Fatal(err)
	}
	return dv
}
