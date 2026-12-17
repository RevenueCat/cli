package cli_test

import (
	"encoding/json"
	"fmt"
	"go/ast"
	"go/parser"
	"go/token"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/cli"
)

// listCases is the one list of commands that render an API page; a new one must
// be added here and register its flags with addListFlags. Audiences is exempt:
// it renders a fixed set, so it has no flags.
var listCases = []struct {
	cmd    string
	args   []string   // positional IDs and flags the command needs
	filter url.Values // query params the command's flags must send on every request
}{
	{"ads units list", []string{"--name", "level", "--ad-format", "rewarded"}, url.Values{"display_name": {"level"}, "ad_format": {"rewarded"}}},
	{"apps list", nil, nil},
	{"api-keys list", nil, nil},
	{"billing invoices", nil, nil},
	{"collaborators list", nil, nil},
	{"audit", []string{"--start-date", "2026-01-01", "--end-date", "2026-01-31"}, url.Values{"start_date": {"2026-01-01"}, "end_date": {"2026-01-31"}}},
	{"charts annotations list", []string{"--start-date", "2026-01-01", "--end-date", "2026-01-31"}, url.Values{"start_date": {"2026-01-01"}, "end_date": {"2026-01-31"}}},
	{"checkpoints list", nil, nil},
	{"customers events", []string{"cus_1", "--sandbox"}, url.Values{"environment": {"sandbox"}}},
	{"customers aliases", []string{"cus_1"}, nil},
	{"customers attributes", []string{"cus_1"}, nil},
	{"customers balances", []string{"cus_1"}, nil},
	{"customers list", []string{"--search", "user+test@example.com"}, url.Values{"search": {"user+test@example.com"}}},
	{"discounts list", nil, nil},
	{"discounts codes list", []string{"discnt_1"}, nil},
	{"entitlements list", nil, nil},
	{"entitlements products", []string{"ent_1"}, nil},
	{"experiments iterations", []string{"exp_1"}, nil},
	{"experiments list", []string{"--status", "running"}, url.Values{"status": {"running"}}},
	{"flows list", []string{"--type", "paywall"}, url.Values{"type": {"paywall"}}},
	{"fonts list", nil, nil},
	{"integrations deliveries list", []string{"intg", "--status", "failed", "--template", "track", "--start-date", "2026-09-01", "--end-date", "2026-09-02"}, url.Values{"status": {"failed"}, "template": {"track"}, "start_date": {"2026-09-01"}, "end_date": {"2026-09-02"}}},
	{"integrations list", []string{"--vendor", "adjust"}, url.Values{"vendor": {"adjust"}}},
	{"integrations vendors list", nil, nil},
	{"invoices for", []string{"cus_1"}, nil},
	{"media-assets list", nil, nil},
	{"offerings list", nil, nil},
	{"offerings packages", []string{"ofr_1"}, nil},
	{"packages products", []string{"pkg_1"}, nil},
	{"paywalls list", nil, nil},
	{"products list", []string{"--app-id", "app_x"}, url.Values{"app_id": {"app_x"}}},
	{"products store list", nil, nil},
	{"projects", nil, nil},
	{"projects list", nil, nil},
	{"purchases entitlements", []string{"pur_1"}, nil},
	{"subscriptions entitlements", []string{"sub_1"}, nil},
	{"subscriptions transactions", []string{"sub_1"}, nil},
	{"targeting list", []string{"--state", "active"}, url.Values{"state": {"active"}}},
	{"virtual-currencies list", nil, nil},
	{"webhooks list", nil, nil},
}

func TestListCommandsHavePaginationFlags(t *testing.T) {
	inTable := map[string]bool{}
	for _, tc := range listCases {
		inTable[tc.cmd] = true
	}
	var walk func(c *cobra.Command)
	walk = func(c *cobra.Command) {
		name := strings.TrimPrefix(c.CommandPath(), "rc ")
		hasCursor := c.LocalFlags().Lookup("cursor") != nil
		if hasCursor && !inTable[name] {
			t.Errorf("%s has --cursor but is missing from listCases", name)
		}
		if inTable[name] {
			delete(inTable, name)
			if !hasCursor || c.LocalFlags().Lookup("limit") == nil {
				t.Errorf("%s must have --limit and --cursor", name)
			}
		}
		for _, sub := range c.Commands() {
			walk(sub)
		}
	}
	walk(cli.NewRootCmd("test"))
	for name := range inTable {
		t.Errorf("listCases has %q but no such command", name)
	}
}

// Every function that renders an API list must also bind --limit/--cursor,
// so a new list command can't skip the flags, even in a file that has others.
func TestListRenderersBindListFlags(t *testing.T) {
	allow := map[string]string{
		"audiences.go": "endpoint is not paginated",
	}
	files, err := filepath.Glob("*.go")
	if err != nil {
		t.Fatal(err)
	}
	fset := token.NewFileSet()
	for _, name := range files {
		if strings.HasSuffix(name, "_test.go") || allow[name] != "" {
			continue
		}
		f, err := parser.ParseFile(fset, name, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, decl := range f.Decls {
			fn, ok := decl.(*ast.FuncDecl)
			if !ok || fn.Body == nil {
				continue
			}
			calls := map[string]bool{}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok {
					fun := call.Fun
					if ix, ok := fun.(*ast.IndexExpr); ok { // renderList[T](...)
						fun = ix.X
					}
					if id, ok := fun.(*ast.Ident); ok {
						calls[id.Name] = true
					}
				}
				return true
			})
			if calls["renderList"] && !calls["addListFlags"] {
				t.Errorf("%s: %s calls renderList without addListFlags", fset.Position(fn.Pos()), fn.Name.Name)
			}
		}
	}
}

// pagedServer serves total items (it_001...) for any GET, honouring limit and starting_after.
type pagedServer struct {
	mu       sync.Mutex
	requests []url.Values
}

func itemID(n int) string { return fmt.Sprintf("it_%03d", n) }

// uuidItemID is itemID for endpoints whose IDs are UUIDs.
func uuidItemID(n int) string { return fmt.Sprintf("00000000-0000-0000-0000-%012d", n) }

func newPagedServer(t *testing.T, total int) (*pagedServer, string) {
	t.Helper()
	return newPagedServerWithIDs(t, total, itemID)
}

func newPagedServerWithIDs(t *testing.T, total int, id func(int) string) (*pagedServer, string) {
	t.Helper()
	ps := &pagedServer{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query()
		ps.mu.Lock()
		ps.requests = append(ps.requests, q)
		ps.mu.Unlock()
		limit, _ := strconv.Atoi(q.Get("limit"))
		if limit == 0 {
			limit = 20
		}
		start := 0
		if after := q.Get("starting_after"); after != "" {
			start, _ = strconv.Atoi(after[strings.LastIndexAny(after, "_-")+1:])
		}
		end := min(start+limit, total)
		items := make([]string, 0, end-start)
		for i := start + 1; i <= end; i++ {
			if strings.HasSuffix(r.URL.Path, "/collaborators") {
				items = append(items, fmt.Sprintf(`{"id":%q,"email":"member@example.com"}`, id(i)))
			} else {
				items = append(items, fmt.Sprintf(`{"id":%q}`, id(i)))
			}
		}
		next := "null"
		if end < total {
			next = fmt.Sprintf(`"%s?starting_after=%s"`, r.URL.Path, id(end))
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(w, `{"object":"list","url":%q,"items":[%s],"next_page":%s}`, r.URL.Path, strings.Join(items, ","), next)
	}))
	t.Cleanup(srv.Close)
	return ps, srv.URL
}

func TestListCommandsPaginate(t *testing.T) {
	for _, tc := range listCases {
		t.Run(tc.cmd, func(t *testing.T) {
			id := itemID
			if tc.cmd == "products store list" { // plan IDs are UUIDs
				id = uuidItemID
			}
			run := func(total int, extra ...string) (*pagedServer, string, string, error) {
				ps, base := newPagedServerWithIDs(t, total, id)
				out, stderr, err := runProjectSetupCommand(t, base, append(slices.Concat(strings.Fields(tc.cmd), tc.args, []string{"--json"}), extra...)...)
				return ps, out, stderr, err
			}
			type envelope struct {
				Data struct {
					Items []struct {
						ID string `json:"id"`
					} `json:"items"`
				} `json:"data"`
				Pagination struct {
					HasMore    bool    `json:"has_more"`
					NextCursor *string `json:"next_cursor"`
				} `json:"pagination"`
				SchemaVersion int `json:"schema_version"`
			}
			decode := func(t *testing.T, out string) envelope {
				t.Helper()
				var env envelope
				if err := json.Unmarshal([]byte(out), &env); err != nil {
					t.Fatalf("decode %q: %v", out, err)
				}
				return env
			}
			limits := func(ps *pagedServer) []string {
				var got []string
				for _, q := range ps.requests {
					got = append(got, q.Get("limit"))
					for k, want := range tc.filter {
						if !slices.Equal(q[k], want) {
							t.Errorf("request %v: %s = %v, want %v", q, k, q[k], want)
						}
					}
				}
				return got
			}

			ps, out, stderr, err := run(300)
			if err != nil || stderr != "" {
				t.Fatalf("default: err=%v stderr=%q", err, stderr)
			}
			env := decode(t, out)
			if got := limits(ps); !slices.Equal(got, []string{"100"}) {
				t.Errorf("default requests = %v, want one with limit=100", got)
			}
			if !env.Pagination.HasMore || env.Pagination.NextCursor == nil || *env.Pagination.NextCursor != id(100) || len(env.Data.Items) != 100 || env.SchemaVersion != 1 {
				t.Errorf("default envelope = %+v", env)
			}

			ps, out, _, err = run(300, "--limit", "150")
			if err != nil {
				t.Fatal(err)
			}
			env = decode(t, out)
			if got := limits(ps); !slices.Equal(got, []string{"100", "50"}) {
				t.Errorf("--limit 150 requests = %v, want 100 then 50", got)
			}
			if len(env.Data.Items) != 150 || !env.Pagination.HasMore || env.Pagination.NextCursor == nil || *env.Pagination.NextCursor != id(150) {
				t.Errorf("--limit 150 envelope = %+v", env.Pagination)
			}

			ps, _, _, err = run(300, "--cursor", id(10))
			if err != nil {
				t.Fatal(err)
			}
			if got := ps.requests[0].Get("starting_after"); got != id(10) {
				t.Errorf("starting_after = %q, want %s", got, id(10))
			}

			_, out, _, err = run(300, "--cursor", id(250))
			if err != nil {
				t.Fatal(err)
			}
			env = decode(t, out)
			if env.Pagination.HasMore || env.Pagination.NextCursor != nil || len(env.Data.Items) != 50 {
				t.Errorf("exhausted envelope = %+v items=%d", env.Pagination, len(env.Data.Items))
			}
			if !strings.Contains(out, `"next_cursor": null`) {
				t.Errorf("exhausted list must emit next_cursor: null:\n%s", out)
			}

			for _, bad := range []string{"0", "1001", "-5", "abc"} {
				ps, _, _, err = run(300, "--limit", bad)
				if err == nil || !strings.Contains(err.Error(), `"--limit" flag: must be 1–1000`) || cli.ExitCodeFor(err) != 2 {
					t.Errorf("--limit %s: err=%v exit=%d, want usage error", bad, err, cli.ExitCodeFor(err))
				}
				if len(ps.requests) != 0 {
					t.Errorf("--limit %s made %d requests", bad, len(ps.requests))
				}
			}
		})
	}
}

func TestCustomerListRejectsEmptySearch(t *testing.T) {
	_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "customers", "list", "--search", "")
	if err == nil || !strings.Contains(err.Error(), "--search must not be empty") {
		t.Fatalf("got %v, want empty search error", err)
	}
}

func TestListPaginationReachableThroughFormat(t *testing.T) {
	_, base := newPagedServer(t, 300)
	out, _, err := runProjectSetupCommand(t, base, "flows", "list", "--json", "--format", ".pagination.next_cursor")
	if err != nil {
		t.Fatal(err)
	}
	if strings.TrimSpace(out) != "it_100" {
		t.Errorf("--format .pagination.next_cursor = %q", out)
	}
}

func TestAudiencesListEmitsExhaustedPagination(t *testing.T) {
	_, base := newPagedServer(t, 3)
	out, _, err := runProjectSetupCommand(t, base, "audiences", "list", "--json")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Pagination struct {
			HasMore    bool    `json:"has_more"`
			NextCursor *string `json:"next_cursor"`
		} `json:"pagination"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if env.Pagination.HasMore || env.Pagination.NextCursor != nil || !strings.Contains(out, `"next_cursor": null`) {
		t.Errorf("audiences pagination = %+v\n%s", env.Pagination, out)
	}
}

func TestListMoreResultsHint(t *testing.T) {
	run := func(t *testing.T, cursor string, extra ...string) (string, string) {
		t.Helper()
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			next := "null"
			if cursor != "" {
				next = fmt.Sprintf("%q", r.URL.Path+"?starting_after="+url.QueryEscape(cursor))
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"object":"list","url":%q,"items":[{"id":"wh_1"}],"next_page":%s}`, r.URL.Path, next)
		}))
		t.Cleanup(srv.Close)
		out, stderr, err := runProjectSetupCommand(t, srv.URL, append([]string{"webhooks", "list", "--limit", "1"}, extra...)...)
		if err != nil {
			t.Fatal(err)
		}
		return out, stderr
	}

	for _, tc := range []struct{ name, cursor, want string }{
		{"plain", "it_100", "--cursor it_100 to continue"},
		{"anonymous id", "$RCAnonymousID:0002", "--cursor '$RCAnonymousID:0002' to continue"},
		{"quote and dollar", "a$b'c", `--cursor 'a$b'\''c' to continue`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			_, stderr := run(t, tc.cursor)
			if want := "More results — add " + tc.want; !strings.Contains(stderr, want) {
				t.Errorf("stderr = %q, want it to contain %q", stderr, want)
			}
		})
	}

	t.Run("exhausted", func(t *testing.T) {
		if _, stderr := run(t, ""); stderr != "" {
			t.Errorf("stderr = %q, want no hint", stderr)
		}
	})
	t.Run("json", func(t *testing.T) {
		out, stderr := run(t, "it_100", "--json")
		if stderr != "" || !strings.Contains(out, `"next_cursor": "it_100"`) {
			t.Errorf("stderr = %q, stdout = %s", stderr, out)
		}
	})
}

func TestAuditInvalidDates(t *testing.T) {
	for _, args := range [][]string{
		{"--start-date", ""},
		{"--end-date="},
		{"--start-date", "2026-02-29"},
		{"--end-date", "today"},
		{"--start-date", "2026-05-02", "--end-date", "2026-05-01"},
	} {
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", append([]string{"audit"}, args...)...)
		if err == nil || !strings.Contains(err.Error(), "date must") {
			t.Errorf("%v: got %v, want date error", args, err)
		}
	}
}
