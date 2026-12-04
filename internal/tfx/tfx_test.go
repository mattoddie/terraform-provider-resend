package tfx_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource"
	"github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/tfsdk"
	"github.com/hashicorp/terraform-plugin-framework/types"
	"github.com/hashicorp/terraform-plugin-go/tftypes"
	"github.com/resend/resend-go/v4"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

type item struct{ ID string }

func TestListAll_Paginates(t *testing.T) {
	all := make([]item, 250)
	for i := range all {
		all[i] = item{ID: fmt.Sprintf("id-%03d", i)}
	}
	var afters []string
	page := func(_ context.Context, opts *resend.ListOptions) ([]item, bool, error) {
		if opts.Limit == nil || *opts.Limit != 100 {
			t.Errorf("limit = %v, want 100", opts.Limit)
		}
		start := 0
		if opts.After != nil {
			afters = append(afters, *opts.After)
			for i, it := range all {
				if it.ID == *opts.After {
					start = i + 1
				}
			}
		}
		end := min(start+100, len(all))
		return all[start:end], end < len(all), nil
	}
	got, err := tfx.ListAll(context.Background(), page, func(i item) string { return i.ID })
	if err != nil {
		t.Fatal(err)
	}
	if len(afters) != 2 || afters[0] != "id-099" || afters[1] != "id-199" {
		t.Fatalf("afters = %v, want [id-099 id-199] (3 calls)", afters)
	}
	if len(got) != 250 {
		t.Fatalf("got %d items, want 250", len(got))
	}
	for i := range got {
		if got[i] != all[i] {
			t.Fatalf("item %d = %v, want %v", i, got[i], all[i])
		}
	}
}

func TestListUpTo_StopsAtMax(t *testing.T) {
	calls := 0
	page := func(_ context.Context, opts *resend.ListOptions) ([]item, bool, error) {
		calls++
		start := 0
		if opts.After != nil {
			_, _ = fmt.Sscanf(*opts.After, "id-%d", &start)
			start++
		}
		out := make([]item, 100)
		for i := range out {
			out[i] = item{ID: fmt.Sprintf("id-%d", start+i)}
		}
		return out, true, nil
	}
	got, err := tfx.ListUpTo(context.Background(), 150, page, func(i item) string { return i.ID })
	if err != nil {
		t.Fatal(err)
	}
	if calls != 2 || len(got) != 150 || got[149].ID != "id-149" {
		t.Fatalf("calls = %d, got %d items (last %v), want 2 calls and 150 items", calls, len(got), got[len(got)-1])
	}
}

// TestListAll_RepeatingCursor checks a page that ends where an earlier one
// did is an error, not an endless loop.
func TestListAll_RepeatingCursor(t *testing.T) {
	for _, tc := range []struct {
		name  string
		pages [][]item
	}{
		{name: "same page again", pages: [][]item{{{ID: "a"}, {ID: "b"}}}},
		{name: "cycle", pages: [][]item{{{ID: "a"}}, {{ID: "b"}}}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			calls := 0
			_, err := tfx.ListAll(context.Background(),
				func(context.Context, *resend.ListOptions) ([]item, bool, error) {
					calls++
					if calls > 10 {
						t.Fatal("ListAll kept paging")
					}
					return tc.pages[(calls-1)%len(tc.pages)], true, nil
				}, func(i item) string { return i.ID })
			if err == nil || !strings.Contains(err.Error(), "never end") {
				t.Fatalf("err = %v, want a repeated-cursor error", err)
			}
		})
	}
}

func TestListAll_PropagatesError(t *testing.T) {
	boom := errors.New("boom")
	calls := 0
	_, err := tfx.ListAll(context.Background(),
		func(context.Context, *resend.ListOptions) ([]item, bool, error) {
			calls++
			if calls == 2 {
				return nil, false, boom
			}
			return []item{{ID: "a"}}, true, nil
		}, func(i item) string { return i.ID })
	if !errors.Is(err, boom) {
		t.Fatalf("err = %v, want boom", err)
	}
}

func TestAddError_PrefixesAction(t *testing.T) {
	var d diag.Diagnostics
	tfx.AddError(&d, "Creating domain", &resend.RateLimitError{Message: "daily_quota_exceeded"})
	if len(d) != 1 || d[0].Summary() != "Creating domain: Resend daily sending quota exceeded" {
		t.Fatalf("diags = %v", d)
	}
}

func importFixtures(t *testing.T) (resource.ImportStateResponse, *tfsdk.ResourceIdentity) {
	t.Helper()
	s := schema.Schema{Attributes: map[string]schema.Attribute{"id": schema.StringAttribute{Computed: true}}}
	idSchema := tfx.IDIdentitySchema("The ID of the object.")
	stateType := s.Type().TerraformType(context.Background())
	idType := idSchema.Type().TerraformType(context.Background())
	resp := resource.ImportStateResponse{
		State:    tfsdk.State{Schema: s, Raw: tftypes.NewValue(stateType, nil)},
		Identity: &tfsdk.ResourceIdentity{Schema: idSchema, Raw: tftypes.NewValue(idType, nil)},
	}
	req := &tfsdk.ResourceIdentity{Schema: idSchema, Raw: tftypes.NewValue(idType, nil)}
	return resp, req
}

func assertIDs(t *testing.T, resp resource.ImportStateResponse, want string) {
	t.Helper()
	if resp.Diagnostics.HasError() {
		t.Fatalf("diags: %v", resp.Diagnostics)
	}
	var st, idn types.String
	resp.Diagnostics.Append(resp.State.GetAttribute(context.Background(), path.Root("id"), &st)...)
	resp.Diagnostics.Append(resp.Identity.GetAttribute(context.Background(), path.Root("id"), &idn)...)
	if st.ValueString() != want || idn.ValueString() != want {
		t.Fatalf("state id=%q identity id=%q, want %q (diags %v)", st.ValueString(), idn.ValueString(), want, resp.Diagnostics)
	}
}

func TestImportIDOrIdentity_ByID(t *testing.T) {
	resp, _ := importFixtures(t)
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{ID: "abc"}, &resp, nil)
	assertIDs(t, resp, "abc")
}

func TestImportIDOrIdentity_ByNaturalKey(t *testing.T) {
	resp, _ := importFixtures(t)
	var seen string
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{ID: "example.com"}, &resp,
		func(_ context.Context, key string) (string, error) {
			seen = key
			return "resolved-id", nil
		})
	if seen != "example.com" {
		t.Fatalf("lookup saw %q", seen)
	}
	assertIDs(t, resp, "resolved-id")
}

func TestImportIDOrIdentity_LookupError(t *testing.T) {
	resp, _ := importFixtures(t)
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{ID: "x"}, &resp,
		func(context.Context, string) (string, error) { return "", errors.New("nope") })
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic")
	}
}

func TestImportIDOrIdentity_ByIdentity(t *testing.T) {
	resp, ident := importFixtures(t)
	if d := ident.SetAttribute(context.Background(), path.Root("id"), "from-identity"); d.HasError() {
		t.Fatal(d)
	}
	called := false
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{Identity: ident}, &resp,
		func(context.Context, string) (string, error) { called = true; return "wrong", nil })
	if called {
		t.Fatal("lookup must not be used for identity imports")
	}
	assertIDs(t, resp, "from-identity")
}

func TestIDIdentitySchema(t *testing.T) {
	a, ok := tfx.IDIdentitySchema("The ID of the object.").Attributes["id"]
	if !ok || !a.IsRequiredForImport() {
		t.Fatalf("id attribute missing or not required for import: %v", a)
	}
	if got := a.GetMarkdownDescription(); got != "The ID of the object." {
		t.Errorf("id description = %q, want the one given", got)
	}
}

func TestImportIDOrIdentity_LookupEmptyAndNotFound(t *testing.T) {
	resp, _ := importFixtures(t)
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{ID: "x.com"}, &resp,
		func(context.Context, string) (string, error) { return "", nil })
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics[0].Summary(), "not found") {
		t.Fatalf("diags = %v", resp.Diagnostics)
	}

	resp, _ = importFixtures(t)
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{ID: "x.com"}, &resp,
		func(context.Context, string) (string, error) {
			return "", &resend.ResendError{StatusCode: 404, Message: "nf"}
		})
	if !resp.Diagnostics.HasError() || !strings.Contains(resp.Diagnostics[0].Summary(), "not found") {
		t.Fatalf("diags = %v", resp.Diagnostics)
	}
}

func TestImportIDOrIdentity_NothingSupplied(t *testing.T) {
	resp, _ := importFixtures(t)
	tfx.ImportIDOrIdentity(context.Background(), resource.ImportStateRequest{}, &resp, nil)
	if !resp.Diagnostics.HasError() {
		t.Fatal("expected an error diagnostic")
	}
}
