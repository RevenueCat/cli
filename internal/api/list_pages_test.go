package api

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
)

type fakeParams struct{ limit *int }

func (p *fakeParams) setPage(limit *int, _ *string) { p.limit = limit }

// fakePages serves total items in server pages of at most maxPageSize.
func fakePages(total int) func(context.Context, *fakeParams) (*Page[int], error) {
	served := 0
	return func(_ context.Context, p *fakeParams) (*Page[int], error) {
		n := min(maxPageSize, total-served)
		items := make([]int, n)
		served += n
		page := &Page[int]{Items: items}
		if served < total {
			page.NextPage = fmt.Sprintf("/x?starting_after=c%d", served)
		}
		return page, nil
	}
}

func TestListPagesDrainCap(t *testing.T) {
	ctx := context.Background()
	page, err := listPages(ctx, ListOptions{All: true}, &fakeParams{}, fakePages(maxDrainItems))
	if err != nil || len(page.Items) != maxDrainItems {
		t.Fatalf("at the cap: items=%v err=%v", page, err)
	}
	page, err = listPages(ctx, ListOptions{All: true}, &fakeParams{}, fakePages(maxDrainItems+1))
	if err == nil || page != nil || !strings.Contains(err.Error(), "more than 10,000 items") {
		t.Fatalf("over the cap: page=%v err=%v", page, err)
	}
}

func TestListPagesStopsOnCanceledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	calls := 0
	_, err := listPages(ctx, ListOptions{All: true}, &fakeParams{}, func(context.Context, *fakeParams) (*Page[int], error) {
		calls++
		cancel()
		return &Page[int]{Items: []int{1}, NextPage: "/x?starting_after=c" + fmt.Sprint(calls)}, nil
	})
	if !errors.Is(err, context.Canceled) || calls != 1 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}

func TestListPagesItemsNeverNil(t *testing.T) {
	page, err := listPages(context.Background(), ListOptions{}, &fakeParams{}, func(context.Context, *fakeParams) (*Page[int], error) {
		return &Page[int]{}, nil
	})
	if err != nil || page.Items == nil {
		t.Fatalf("page=%v err=%v", page, err)
	}
}

func TestListPagesRejectsLimitAboveMax(t *testing.T) {
	calls := 0
	_, err := listPages(context.Background(), ListOptions{Limit: MaxListLimit + 1}, &fakeParams{}, func(context.Context, *fakeParams) (*Page[int], error) {
		calls++
		return &Page[int]{}, nil
	})
	if err == nil || calls != 0 {
		t.Fatalf("err=%v calls=%d", err, calls)
	}
}
