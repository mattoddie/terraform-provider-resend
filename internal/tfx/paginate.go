package tfx

import (
	"context"
	"fmt"

	"github.com/resend/resend-go/v4"
)

const listPageSize = 100

// ListAll collects every item from a cursor-paginated list endpoint, in pages
// of 100, until page reports no more items or returns an empty page.
func ListAll[T any](
	ctx context.Context,
	page func(ctx context.Context, opts *resend.ListOptions) (items []T, hasMore bool, err error),
	id func(T) string,
) ([]T, error) {
	return ListUpTo(ctx, 0, page, id)
}

// ListUpTo is ListAll stopping at max items (max <= 0 means no limit), so
// list resources honour Terraform's limit without reading a large account.
// It fails rather than loop forever if a page ends with an item that ended
// an earlier page, which would make the next cursor repeat.
func ListUpTo[T any](
	ctx context.Context,
	maxItems int,
	page func(ctx context.Context, opts *resend.ListOptions) (items []T, hasMore bool, err error),
	id func(T) string,
) ([]T, error) {
	var all []T
	var after *string
	seen := map[string]bool{}
	for {
		limit := listPageSize
		items, hasMore, err := page(ctx, &resend.ListOptions{Limit: &limit, After: after})
		if err != nil {
			return nil, err
		}
		all = append(all, items...)
		if maxItems > 0 && len(all) >= maxItems {
			return all[:maxItems], nil
		}
		if !hasMore || len(items) == 0 {
			return all, nil
		}
		last := id(items[len(items)-1])
		if seen[last] {
			return nil, fmt.Errorf("the Resend API returned the page after %q again, so listing would never end; "+
				"please report this", last)
		}
		seen[last] = true
		after = &last
	}
}
