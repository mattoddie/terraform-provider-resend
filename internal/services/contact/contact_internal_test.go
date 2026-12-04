package contact

import (
	"context"
	"math/big"
	"net/http"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/action"
	"github.com/hashicorp/terraform-plugin-framework/attr"
	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/clients"
	"github.com/mattoddie/terraform-provider-resend/internal/fakeresend"
)

func number(t *testing.T, s string) types.Number {
	t.Helper()
	f, _, err := big.ParseFloat(s, 10, 512, big.ToNearestEven)
	if err != nil {
		t.Fatal(err)
	}
	return types.NumberValue(f)
}

func TestPropertiesValue(t *testing.T) {
	obj := func(elems map[string]attr.Value) types.Dynamic {
		typesOf := map[string]attr.Type{}
		for k, v := range elems {
			typesOf[k] = v.Type(context.Background())
		}
		return types.DynamicValue(types.ObjectValueMust(typesOf, elems))
	}
	strMap := func(elems map[string]attr.Value) types.Dynamic {
		return types.DynamicValue(types.MapValueMust(types.StringType, elems))
	}
	api := map[string]resend.ContactPropertyValue{
		"city": {Value: "London", Type: "string"},
		"age":  {Value: 36.5, Type: "number"},
	}
	for _, tc := range []struct {
		name  string
		api   map[string]resend.ContactPropertyValue
		prior types.Dynamic
		all   bool
		want  types.Dynamic
	}{
		{"none", nil, types.DynamicNull(), true, types.DynamicNull()},
		{"null values are left out", map[string]resend.ContactPropertyValue{"x": {Type: "string"}}, types.DynamicNull(), true, types.DynamicNull()},
		{"empty object kept", api, obj(map[string]attr.Value{}), false, obj(map[string]attr.Value{})},
		{"typed by the API", api, types.DynamicNull(), true,
			obj(map[string]attr.Value{"city": types.StringValue("London"), "age": number(t, "36.5")})},
		{"null prior stays null", api, types.DynamicNull(), false, types.DynamicNull()},
		{"only managed keys are read", api, obj(map[string]attr.Value{"city": types.StringValue("Rome")}), false,
			obj(map[string]attr.Value{"city": types.StringValue("London")})},
		{"a managed key the API lacks is dropped", map[string]resend.ContactPropertyValue{"age": {Value: 1.0, Type: "number"}},
			obj(map[string]attr.Value{"city": types.StringValue("Rome"), "age": number(t, "1")}), false,
			obj(map[string]attr.Value{"age": number(t, "1")})},
		{"decimal kept as written", api, obj(map[string]attr.Value{"age": number(t, "36.50")}), true,
			obj(map[string]attr.Value{"city": types.StringValue("London"), "age": number(t, "36.50")})},
		{"a string written for a number is kept", map[string]resend.ContactPropertyValue{"age": {Value: 7.0, Type: "number"}},
			obj(map[string]attr.Value{"age": types.StringValue("7")}), false, obj(map[string]attr.Value{"age": types.StringValue("7")})},
		{"a map stays a map", map[string]resend.ContactPropertyValue{"city": {Value: "Paris", Type: "string"}},
			strMap(map[string]attr.Value{"city": types.StringValue("Rome")}), false, strMap(map[string]attr.Value{"city": types.StringValue("Paris")})},
		{"a map with a mixed result becomes an object", api, strMap(map[string]attr.Value{"city": types.StringValue("Rome")}), true,
			obj(map[string]attr.Value{"city": types.StringValue("London"), "age": number(t, "36.5")})},
		{"booleans are read", map[string]resend.ContactPropertyValue{"vip": {Value: true, Type: "boolean"}}, types.DynamicNull(), true,
			obj(map[string]attr.Value{"vip": types.BoolValue(true)})},
	} {
		if got := propertiesValue(tc.api, tc.prior, tc.all); !got.Equal(tc.want) {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestPropertiesRequest_RemovesDroppedKeys(t *testing.T) {
	prior := types.DynamicValue(types.ObjectValueMust(
		map[string]attr.Type{"city": types.StringType, "age": types.NumberType},
		map[string]attr.Value{"city": types.StringValue("London"), "age": number(t, "36")}))
	plan := types.DynamicValue(types.MapValueMust(types.NumberType, map[string]attr.Value{"age": number(t, "37.5")}))
	var diags diag.Diagnostics
	got := propertiesRequest(plan, prior, &diags)
	if diags.HasError() || len(got) != 2 || got["city"] != nil || got["age"] != 37.5 {
		t.Errorf("got %v (diags %v), want city: nil, age: 37.5", got, diags)
	}
}

// TestPropertiesRequest_NullPlanKeepsAll checks that an unset properties
// attribute removes nothing, even with every property in the prior state
// (after an import).
func TestPropertiesRequest_NullPlanKeepsAll(t *testing.T) {
	prior := types.DynamicValue(types.ObjectValueMust(
		map[string]attr.Type{"city": types.StringType},
		map[string]attr.Value{"city": types.StringValue("London")}))
	var diags diag.Diagnostics
	if got := propertiesRequest(types.DynamicNull(), prior, &diags); diags.HasError() || len(got) != 0 {
		t.Errorf("got %v (diags %v), want nothing", got, diags)
	}
}

// TestTopicSubscriptionDelete_TopicGone checks that destroying a subscription
// whose topic no longer exists sends nothing and reports no error.
func TestTopicSubscriptionDelete_TopicGone(t *testing.T) {
	fake := fakeresend.New()
	t.Cleanup(fake.Close)
	c, err := clients.New(clients.Config{APIKey: fakeresend.APIKey, BaseURL: fake.URL(), RequestsPerSecond: 100, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	r := &topicSubscriptionResource{client: c}
	ctx := context.Background()
	var schemaResp resource.SchemaResponse
	r.Schema(ctx, resource.SchemaRequest{}, &schemaResp)
	state := tfsdk.State{Schema: schemaResp.Schema, Raw: tftypes.NewValue(schemaResp.Schema.Type().TerraformType(ctx), nil)}
	if d := state.Set(ctx, &topicSubscriptionModel{
		ID: types.StringValue("c/t"), ContactID: types.StringValue("c"), TopicID: types.StringValue("d91cd9bd-1176-453e-8fc1-35364d380206"),
		Subscription: types.StringValue("opt_out"),
	}); d.HasError() {
		t.Fatal(d)
	}
	var resp resource.DeleteResponse
	r.Delete(ctx, resource.DeleteRequest{State: state}, &resp)
	if resp.Diagnostics.HasError() {
		t.Fatalf("diags: %v", resp.Diagnostics)
	}
	for _, req := range fake.Requests() {
		if req.Method == http.MethodPatch {
			t.Errorf("unexpected %s %s", req.Method, req.Path)
		}
	}
}

// TestImportWait_UnknownStatus checks that an import status the provider does
// not know stops the wait with a warning, not an error.
func TestImportWait_UnknownStatus(t *testing.T) {
	fake := fakeresend.New()
	t.Cleanup(fake.Close)
	c, err := clients.New(clients.Config{APIKey: fakeresend.APIKey, BaseURL: fake.URL(), RequestsPerSecond: 100, UserAgent: "test"})
	if err != nil {
		t.Fatal(err)
	}
	fake.FailNext(http.MethodGet, "/contacts/imports/", http.StatusOK, nil,
		`{"object":"contact_import","id":"i1","status":"paused","created_at":"now"}`)
	var progress []string
	resp := action.InvokeResponse{SendProgress: func(e action.InvokeProgressEvent) { progress = append(progress, e.Message) }}
	(&importAction{client: c}).wait(context.Background(), "i1", &resp)
	if resp.Diagnostics.HasError() || resp.Diagnostics.WarningsCount() != 1 ||
		resp.Diagnostics.Warnings()[0].Summary() != "Unknown contact import status" {
		t.Errorf("diags = %v, want one unknown-status warning", resp.Diagnostics)
	}
	if len(progress) != 0 {
		t.Errorf("progress = %v, want none", progress)
	}
}
