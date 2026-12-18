package api_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/revenuecat/cli/internal/api"
)

func TestPageNextCursor(t *testing.T) {
	cases := map[string]struct {
		nextPage string
		want     string
	}{
		"parses starting_after": {"https://api.revenuecat.com/v2/projects/p/fonts?starting_after=font_abc&limit=2", "font_abc"},
		"relative url":          {"/v2/projects/p/media_assets?starting_after=medas_x", "medas_x"},
		"no next page":          {"", ""},
		"no cursor param":       {"https://api.revenuecat.com/v2/projects/p/fonts", ""},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			got := api.Page[int]{NextPage: c.nextPage}.NextCursor()
			if got != c.want {
				t.Fatalf("NextCursor(%q) = %q, want %q", c.nextPage, got, c.want)
			}
		})
	}
}

// pagedServer serves pages keyed by the starting_after cursor ("" = first)
// and answers failCursor with a 400.
func pagedServer(t *testing.T, pages map[string]string, failCursor string) (*httptest.Server, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		cursor := r.URL.Query().Get("starting_after")
		if cursor != "" && cursor == failCursor {
			http.Error(w, `{"message":"bad"}`, http.StatusBadRequest)
			return
		}
		body, ok := pages[cursor]
		if !ok {
			t.Errorf("unexpected cursor %q", cursor)
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv, &queries
}

func TestListAllDrainsEveryPage(t *testing.T) {
	srv, queries := pagedServer(t, map[string]string{
		"":     `{"items":[{"id":"aud1"},{"id":"aud2"}],"next_page":"/v2/projects/p/audiences?starting_after=aud2"}`,
		"aud2": `{"items":[{"id":"aud3"}],"next_page":"/v2/projects/p/audiences?starting_after=aud3"}`,
		"aud3": `{"items":[{"id":"aud4"}]}`,
	}, "")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	page, err := c.Entitlements.List(context.Background(), "p", api.ListOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, a := range page.Items {
		ids = append(ids, a.ID)
	}
	if got := strings.Join(ids, ","); got != "aud1,aud2,aud3,aud4" {
		t.Fatalf("ids = %s", got)
	}
	if page.NextPage != "" {
		t.Fatalf("NextPage = %q, want empty", page.NextPage)
	}
	if len(*queries) != 3 {
		t.Fatalf("requests = %v, want 3", *queries)
	}
}

func TestListAllEmptyEncodesItemsAsArray(t *testing.T) {
	srv, _ := pagedServer(t, map[string]string{"": `{"items":[]}`}, "")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	page, err := c.Entitlements.List(context.Background(), "p", api.ListOptions{All: true})
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), `"items":[]`) {
		t.Fatalf("got %s", b)
	}
}

func TestListAllErrorOnLaterPage(t *testing.T) {
	srv, _ := pagedServer(t, map[string]string{
		"": `{"items":[{"id":"aud1"}],"next_page":"/v2/projects/p/audiences?starting_after=aud1"}`,
	}, "aud1")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	if page, err := c.Entitlements.List(context.Background(), "p", api.ListOptions{All: true}); err == nil {
		t.Fatalf("want error, got %d items", len(page.Items))
	}
}

func TestListAllErrorsWhenCursorRepeats(t *testing.T) {
	srv, queries := pagedServer(t, map[string]string{
		"":     `{"items":[{"id":"aud1"}],"next_page":"/v2/projects/p/audiences?starting_after=aud1"}`,
		"aud1": `{"items":[{"id":"aud1"}],"next_page":"/v2/projects/p/audiences?starting_after=aud1"}`,
	}, "")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	if _, err := c.Entitlements.List(context.Background(), "p", api.ListOptions{All: true}); err == nil {
		t.Fatal("want error for a repeated cursor")
	}
	if len(*queries) != 2 {
		t.Fatalf("requests = %v, want 2", *queries)
	}
}

func TestProductsListAllKeepsAppFilterWhileDraining(t *testing.T) {
	srv, queries := pagedServer(t, map[string]string{
		"":      `{"items":[{"id":"prod1"}],"next_page":"/v2/projects/p/products?app_id=app1&starting_after=prod1"}`,
		"prod1": `{"items":[{"id":"prod2"}]}`,
	}, "")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	page, err := c.Products.List(context.Background(), "p", api.ProductListOptions{ListOptions: api.ListOptions{All: true}, AppID: "app1"})
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 2 {
		t.Fatalf("items = %d, want 2", len(page.Items))
	}
	want := []string{"app_id=app1&limit=100", "app_id=app1&limit=100&starting_after=prod1"}
	if !slices.Equal(*queries, want) {
		t.Fatalf("queries = %v, want %v", *queries, want)
	}
}

func TestListAllSendsMaxLimit(t *testing.T) {
	ctx := context.Background()
	all := api.ListOptions{All: true}
	calls := map[string]func(c *api.Client) error{
		"entitlements": func(c *api.Client) error { _, err := c.Entitlements.List(ctx, "p", all); return err },
		"offerings":    func(c *api.Client) error { _, err := c.Offerings.List(ctx, "p", all); return err },
		"packages":     func(c *api.Client) error { _, err := c.Packages.List(ctx, "p", "o", all); return err },
		"paywalls":     func(c *api.Client) error { _, err := c.Paywalls.List(ctx, "p", all); return err },
		"products": func(c *api.Client) error {
			_, err := c.Products.List(ctx, "p", api.ProductListOptions{ListOptions: all})
			return err
		},
		"webhooks": func(c *api.Client) error { _, err := c.Webhooks.List(ctx, "p", all); return err },
		"flows": func(c *api.Client) error {
			_, err := c.Flows.List(ctx, "p", api.FlowListOptions{ListOptions: all})
			return err
		},
		"targeting": func(c *api.Client) error {
			_, err := c.TargetingRules.List(ctx, "p", api.ListTargetingRulesOptions{ListOptions: all})
			return err
		},
		"experiments": func(c *api.Client) error {
			_, err := c.Experiments.List(ctx, "p", api.ListExperimentsOptions{ListOptions: all})
			return err
		},
		"apps":     func(c *api.Client) error { _, err := c.Apps.List(ctx, "p", all); return err },
		"projects": func(c *api.Client) error { _, err := c.Projects.List(ctx, all); return err },
		"store state plans": func(c *api.Client) error {
			_, err := c.StoreStatePlans.List(ctx, "p", api.StoreStatePlanListOptions{ListOptions: all})
			return err
		},
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			srv, queries := pagedServer(t, map[string]string{"": `{"items":[]}`}, "")
			c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
			if err := call(c); err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*queries, []string{"limit=100"}) {
				t.Fatalf("queries = %v, want limit=100", *queries)
			}
		})
	}
}

func TestListReturnsOnlyFirstPage(t *testing.T) {
	srv, queries := pagedServer(t, map[string]string{
		"": `{"items":[{"id":"aud1"}],"next_page":"/v2/projects/p/audiences?starting_after=aud1"}`,
	}, "")
	c := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
	page, err := c.Audiences.GetAll(context.Background(), "p")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Items) != 1 || page.NextPage == "" || len(*queries) != 1 {
		t.Fatalf("items=%d next=%q requests=%v", len(page.Items), page.NextPage, *queries)
	}
}

// listServer serves a flat list of total items keyed by the starting_after
// cursor and the requested limit, like the real API.
func listServer(t *testing.T, total int) (*httptest.Server, *[]string) {
	t.Helper()
	var queries []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		queries = append(queries, r.URL.RawQuery)
		q := r.URL.Query()
		start := 0
		if after := q.Get("starting_after"); after != "" {
			n, err := strconv.Atoi(strings.TrimPrefix(after, "wf_"))
			if err != nil {
				t.Errorf("bad cursor %q", after)
			}
			start = n + 1
		}
		limit := 20
		if v := q.Get("limit"); v != "" {
			limit, _ = strconv.Atoi(v)
		}
		end := min(start+limit, total)
		items := make([]string, 0, end-start)
		for i := start; i < end; i++ {
			items = append(items, fmt.Sprintf(`{"id":"wf_%d"}`, i))
		}
		next := ""
		if end < total {
			next = fmt.Sprintf(`,"next_page":"/v2/projects/p/flows?starting_after=wf_%d"`, end-1)
		}
		_, _ = fmt.Fprintf(w, `{"object":"list","items":[%s]%s}`, strings.Join(items, ","), next)
	}))
	t.Cleanup(srv.Close)
	return srv, &queries
}

func TestFlowsListPagination(t *testing.T) {
	cases := map[string]struct {
		total       int
		opts        api.ListOptions
		wantQueries []string
		wantItems   int
		wantNext    string
	}{
		"limit 0 sends no limit": {
			total: 50, opts: api.ListOptions{},
			wantQueries: []string{"type=paywall"}, wantItems: 20, wantNext: "wf_19",
		},
		"limit 0 resumes from cursor": {
			total: 50, opts: api.ListOptions{StartingAfter: "wf_9"},
			wantQueries: []string{"starting_after=wf_9&type=paywall"}, wantItems: 20, wantNext: "wf_29",
		},
		"limit over page size splits requests": {
			total: 400, opts: api.ListOptions{Limit: 250},
			wantQueries: []string{
				"limit=100&type=paywall",
				"limit=100&starting_after=wf_99&type=paywall",
				"limit=50&starting_after=wf_199&type=paywall",
			},
			wantItems: 250, wantNext: "wf_249",
		},
		"limit larger than the list stops at the end": {
			total: 130, opts: api.ListOptions{Limit: 500},
			wantQueries: []string{"limit=100&type=paywall", "limit=100&starting_after=wf_99&type=paywall"},
			wantItems:   130, wantNext: "",
		},
		"limit equal to the list leaves no cursor": {
			total: 100, opts: api.ListOptions{Limit: 100},
			wantQueries: []string{"limit=100&type=paywall"}, wantItems: 100, wantNext: "",
		},
		"all drains": {
			total: 250, opts: api.ListOptions{All: true},
			wantQueries: []string{
				"limit=100&type=paywall",
				"limit=100&starting_after=wf_99&type=paywall",
				"limit=100&starting_after=wf_199&type=paywall",
			},
			wantItems: 250, wantNext: "",
		},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			srv, queries := listServer(t, c.total)
			client := api.NewClient(api.Options{APIKey: "sk_test", BaseURL: srv.URL})
			page, err := client.Flows.List(context.Background(), "p", api.FlowListOptions{ListOptions: c.opts, Type: []string{"paywall"}})
			if err != nil {
				t.Fatal(err)
			}
			if !slices.Equal(*queries, c.wantQueries) {
				t.Fatalf("queries = %v, want %v", *queries, c.wantQueries)
			}
			if len(page.Items) != c.wantItems || page.NextCursor() != c.wantNext {
				t.Fatalf("items=%d next=%q, want %d / %q", len(page.Items), page.NextCursor(), c.wantItems, c.wantNext)
			}
			if page.Object != "list" {
				t.Fatalf("Object = %q", page.Object)
			}
		})
	}
}
