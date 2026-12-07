package api

import (
	"context"
	"fmt"
	"net/url"
)

// ListOptions are shared cursor-pagination params.
type ListOptions struct {
	Limit         int
	StartingAfter string
}

// cursor returns the options as generated list params; zero values are omitted.
func (o *ListOptions) cursor() (limit *int, startingAfter *string) {
	if o == nil {
		return nil, nil
	}
	if o.Limit > 0 {
		limit = &o.Limit
	}
	if o.StartingAfter != "" {
		startingAfter = &o.StartingAfter
	}
	return limit, startingAfter
}

// NextCursor is the starting_after cursor for the next page, read from the
// next_page URL. Empty on the last page.
func (p Page[T]) NextCursor() string {
	if p.NextPage == "" {
		return ""
	}
	u, err := url.Parse(p.NextPage)
	if err != nil {
		return ""
	}
	return u.Query().Get("starting_after")
}

// maxPageSize is the largest limit the API accepts; drains use it to minimise round trips.
const maxPageSize = 100

// optional returns nil for the zero value, so unset options are omitted.
func optional[T comparable](v T) *T {
	var zero T
	if v == zero {
		return nil
	}
	return &v
}

// enumSlice converts string options into a generated enum slice, nil when empty.
func enumSlice[T ~string](values []string) *[]T {
	if len(values) == 0 {
		return nil
	}
	out := make([]T, len(values))
	for i, v := range values {
		out[i] = T(v)
	}
	return &out
}

// drain follows next_page until exhausted, so callers that need the complete
// set (pickers, lookups) don't silently truncate at the first page. fetch is
// called with the starting_after cursor (nil for the first page). Object/URL
// come from the first page; NextPage is always empty on return.
func drain[T any](ctx context.Context, fetch func(ctx context.Context, startingAfter *string) (*Page[T], error)) (*Page[T], error) {
	out := Page[T]{Items: []T{}}
	var cursor *string
	for {
		page, err := fetch(ctx, cursor)
		if err != nil {
			return nil, err
		}
		if out.Object == "" {
			out.Object, out.URL = page.Object, page.URL
		}
		out.Items = append(out.Items, page.Items...)
		next := page.NextCursor()
		if next == "" {
			return &out, nil
		}
		if cursor != nil && next == *cursor {
			return nil, fmt.Errorf("pagination did not advance: next_page repeated cursor %q", next)
		}
		cursor = &next
	}
}
