package tfx

import (
	"context"
	"iter"

	"github.com/hashicorp/terraform-plugin-framework/diag"
	"github.com/hashicorp/terraform-plugin-framework/list"
	"github.com/hashicorp/terraform-plugin-framework/path"
)

// ListResults builds a list resource's Results for an "id" identity: one per
// item up to req.Limit (when above 0), named and identified by describe. With
// include_resource, fill sets each result's resource and diagnostics.
func ListResults[T any](
	ctx context.Context,
	req list.ListRequest,
	items []T,
	describe func(T) (id, displayName string),
	fill func(item T, result *list.ListResult),
) iter.Seq[list.ListResult] {
	return func(push func(list.ListResult) bool) {
		for i, item := range items {
			if req.Limit > 0 && int64(i) >= req.Limit {
				return
			}
			id, name := describe(item)
			result := req.NewListResult(ctx)
			result.DisplayName = name
			result.Diagnostics.Append(result.Identity.SetAttribute(ctx, path.Root("id"), id)...)
			if req.IncludeResource {
				fill(item, &result)
			}
			if !push(result) {
				return
			}
		}
	}
}

// ListError is the Results of a failed listing: one result with the error,
// its summary prefixed by action ("Listing domains").
func ListError(action string, err error) iter.Seq[list.ListResult] {
	var diags diag.Diagnostics
	AddError(&diags, action, err)
	return list.ListResultsStreamDiagnostics(diags)
}
