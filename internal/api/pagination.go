package api

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"strconv"
)

// ListOptions are shared cursor-pagination params; every List method embeds them.
type ListOptions struct {
	// Limit is the total number of items wanted. 0 sends no limit param (server default page size).
	Limit int
	// StartingAfter resumes the list after this ID.
	StartingAfter string
	// All follows next_page to the end of the list, erroring past maxDrainItems.
	All bool
}

// pageParams is implemented by codegen for every generated params struct with limit and starting_after.
type pageParams interface {
	setPage(limit *int, startingAfter *string)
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

const (
	// maxPageSize is the largest limit the API accepts per request.
	maxPageSize = 100
	// MaxListLimit is the largest total Limit listPages accepts.
	MaxListLimit = 1000
	// maxDrainItems bounds ListOptions.All so a huge list can't run unbounded requests.
	maxDrainItems = 10_000
)

// ErrTooManyItems is returned when a drain passes maxDrainItems.
var ErrTooManyItems = errors.New("more than " + Thousands(maxDrainItems) + " items; narrow the request")

// Thousands formats a non-negative n with comma separators, e.g. 10000 as "10,000".
func Thousands(n int) string {
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s
}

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

// listPages is the only code that turns ListOptions into requests. params
// must be non-nil; its filters are sent unchanged on every request. A Limit
// request asks for exactly the remainder on its last call, so NextPage (from
// the last server page) is the correct resume point.
func listPages[T any, P pageParams](ctx context.Context, opts ListOptions, params P, call func(context.Context, P) (*Page[T], error)) (*Page[T], error) {
	return scanPages(ctx, opts, params, call, nil)
}

// scanPages is listPages that also stops after the first page for which
// stop(page.Items) is true, e.g. to find one item without draining the list.
func scanPages[T any, P pageParams](ctx context.Context, opts ListOptions, params P, call func(context.Context, P) (*Page[T], error), stop func([]T) bool) (*Page[T], error) {
	if opts.Limit > MaxListLimit {
		return nil, fmt.Errorf("limit %d is above the maximum of %d", opts.Limit, MaxListLimit)
	}
	out := Page[T]{Items: []T{}}
	cursor := opts.StartingAfter
	for first := true; ; first = false {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var limit *int
		switch {
		case opts.All:
			limit = new(maxPageSize)
		case opts.Limit > 0:
			limit = new(min(opts.Limit-len(out.Items), maxPageSize))
		}
		params.setPage(limit, optional(cursor))
		page, err := call(ctx, params)
		if err != nil {
			return nil, err
		}
		if first {
			out.Object, out.URL = page.Object, page.URL
		}
		out.Items = append(out.Items, page.Items...)
		out.NextPage = page.NextPage
		if stop != nil && stop(page.Items) {
			return &out, nil
		}
		if opts.All && len(out.Items) > maxDrainItems {
			return nil, ErrTooManyItems
		}
		next := page.NextCursor()
		if next == "" || (!opts.All && (opts.Limit == 0 || len(out.Items) >= opts.Limit)) {
			return &out, nil
		}
		if next == cursor {
			return nil, fmt.Errorf("pagination did not advance: next_page repeated cursor %q", next)
		}
		cursor = next
	}
}

// completeNested returns an expanded nested list in full. Expansion embeds only
// the first page of each nested list, so any remainder is fetched with list,
// which resumes after the given cursor ("" lists from the start) and drains.
func completeNested[T any](ctx context.Context, nested *Page[T], list func(ctx context.Context, startingAfter string) (*Page[T], error)) (*Page[T], error) {
	cursor := ""
	if nested != nil {
		if nested.NextPage == "" {
			return nested, nil
		}
		if cursor = nested.NextCursor(); cursor == "" {
			return nested, nil
		}
	}
	rest, err := list(ctx, cursor)
	if err != nil {
		return nil, err
	}
	if nested == nil {
		return rest, nil
	}
	nested.Items = append(nested.Items, rest.Items...)
	nested.NextPage = rest.NextPage
	return nested, nil
}

// ListOperation describes a project-scoped, paginated GET. Parameter is the
// optional second path parameter. Each Fetch owns its copy of the filters.
type ListOperation[T, P any] struct {
	Fields                 []InputField
	Account                bool
	ID, Summary, Parameter string
	Fetch                  func(context.Context, *Client, string, string, ListOptions, P) (*Page[T], error)
}
