package tfx_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
	"github.com/hashicorp/terraform-plugin-framework/resource/identityschema"
	rschema "github.com/hashicorp/terraform-plugin-framework/resource/schema"
	"github.com/hashicorp/terraform-plugin-framework/types"

	"github.com/mattoddie/terraform-provider-resend/internal/tfx"
)

type listItem struct{ id, name string }

func listRequest(limit int64, include bool) list.ListRequest {
	return list.ListRequest{
		Limit:           limit,
		IncludeResource: include,
		ResourceSchema: rschema.Schema{Attributes: map[string]rschema.Attribute{
			"id": rschema.StringAttribute{Computed: true},
		}},
		ResourceIdentitySchema: identityschema.Schema{Attributes: map[string]identityschema.Attribute{
			"id": identityschema.StringAttribute{RequiredForImport: true},
		}},
	}
}

func collect(ctx context.Context, t *testing.T, req list.ListRequest, items []listItem, stopAfter int) ([]list.ListResult, []string) {
	t.Helper()
	var filled []string
	var got []list.ListResult
	tfx.ListResults(ctx, req, items, func(i listItem) (string, string) { return i.id, i.name },
		func(i listItem, r *list.ListResult) {
			filled = append(filled, i.id)
			r.Diagnostics.Append(r.Resource.SetAttribute(ctx, path.Root("id"), i.id)...)
		})(func(r list.ListResult) bool {
		got = append(got, r)
		return stopAfter <= 0 || len(got) < stopAfter
	})
	return got, filled
}

func TestListResults(t *testing.T) {
	ctx := context.Background()
	items := []listItem{{"a", "A"}, {"b", "B"}, {"c", "C"}}

	got, filled := collect(ctx, t, listRequest(0, true), items, 0)
	if len(got) != 3 || len(filled) != 3 {
		t.Fatalf("no limit: %d results, %d filled; want 3, 3", len(got), len(filled))
	}
	for i, r := range got {
		var id types.String
		r.Diagnostics.Append(r.Identity.GetAttribute(ctx, path.Root("id"), &id)...)
		var rid types.String
		r.Diagnostics.Append(r.Resource.GetAttribute(ctx, path.Root("id"), &rid)...)
		if r.Diagnostics.HasError() || r.DisplayName != items[i].name || id.ValueString() != items[i].id || rid.ValueString() != items[i].id {
			t.Errorf("result %d = %q, identity %v, resource id %v, diags %v", i, r.DisplayName, id, rid, r.Diagnostics)
		}
	}

	if got, _ := collect(ctx, t, listRequest(2, true), items, 0); len(got) != 2 {
		t.Errorf("limit 2: %d results", len(got))
	}
	if _, filled := collect(ctx, t, listRequest(0, false), items, 0); len(filled) != 0 {
		t.Errorf("without include_resource: filled %v", filled)
	}
	if got, filled := collect(ctx, t, listRequest(0, true), items, 1); len(got) != 1 || len(filled) != 1 {
		t.Errorf("consumer stops after 1: %d results, %d filled", len(got), len(filled))
	}
}

func TestListResultsWithIdentity(t *testing.T) {
	ctx := context.Background()
	req := list.ListRequest{
		Limit:          1,
		ResourceSchema: listRequest(0, false).ResourceSchema,
		ResourceIdentitySchema: identityschema.Schema{Attributes: map[string]identityschema.Attribute{
			"parent_id": identityschema.StringAttribute{RequiredForImport: true},
			"child_id":  identityschema.StringAttribute{RequiredForImport: true},
		}},
	}
	items := []listItem{{"a", "A"}, {"b", "B"}}
	var got []list.ListResult
	tfx.ListResultsWithIdentity(ctx, req, items,
		func(i listItem) (map[string]string, string) {
			return map[string]string{"parent_id": "p", "child_id": i.id}, i.name
		},
		func(listItem, *list.ListResult) { t.Error("filled without include_resource") },
	)(func(r list.ListResult) bool {
		got = append(got, r)
		return true
	})
	if len(got) != 1 {
		t.Fatalf("limit 1: %d results", len(got))
	}
	var parent, child types.String
	got[0].Diagnostics.Append(got[0].Identity.GetAttribute(ctx, path.Root("parent_id"), &parent)...)
	got[0].Diagnostics.Append(got[0].Identity.GetAttribute(ctx, path.Root("child_id"), &child)...)
	if got[0].Diagnostics.HasError() || got[0].DisplayName != "A" || parent.ValueString() != "p" || child.ValueString() != "a" {
		t.Errorf("result = %q, identity %v/%v, diags %v", got[0].DisplayName, parent, child, got[0].Diagnostics)
	}
}

func TestListError(t *testing.T) {
	var got []list.ListResult
	tfx.ListError("Listing things", errors.New("boom"))(func(r list.ListResult) bool {
		got = append(got, r)
		return true
	})
	if len(got) != 1 || got[0].Diagnostics.ErrorsCount() != 1 {
		t.Fatalf("got %v", got)
	}
	if d := got[0].Diagnostics.Errors()[0]; !strings.Contains(d.Summary()+d.Detail(), "boom") {
		t.Errorf("error = %s: %s", d.Summary(), d.Detail())
	}
}
