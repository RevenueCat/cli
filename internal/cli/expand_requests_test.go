package cli_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync"
	"testing"
)

// nestedPageSize is how many items the API embeds in an expanded nested list.
const nestedPageSize = 10

type requestLog struct {
	mu    sync.Mutex
	paths []string
}

func (l *requestLog) add(path string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.paths = append(l.paths, path)
}

// count returns the requests whose path matches pattern, where "*" matches one segment.
func (l *requestLog) count(pattern string) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	want := strings.Split(pattern, "/")
	n := 0
	for _, p := range l.paths {
		got := strings.Split(p, "/")
		if len(got) != len(want) {
			continue
		}
		match := true
		for i := range want {
			match = match && (want[i] == "*" || want[i] == got[i])
		}
		if match {
			n++
		}
	}
	return n
}

// cursorIndex is the numeric suffix of an ID such as pkg_3_7, 0 for no cursor.
func cursorIndex(cursor string) int {
	n, _ := strconv.Atoi(cursor[strings.LastIndex(cursor, "_")+1:])
	return n
}

// listJSON renders one page of children 1..total of at most limit items after cursor.
func listJSON(path, cursor string, limit, total int, id func(int) string, render func(string) string) string {
	from := 0
	if cursor != "" {
		from = cursorIndex(cursor)
	}
	to := min(from+limit, total)
	items := []string{}
	for i := from + 1; i <= to; i++ {
		items = append(items, render(id(i)))
	}
	next := "null"
	if to < total {
		next = fmt.Sprintf(`"%s?starting_after=%s"`, path, id(to))
	}
	return fmt.Sprintf(`{"object":"list","items":[%s],"next_page":%s}`, strings.Join(items, ","), next)
}

func pageLimit(r *http.Request) int {
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	if limit == 0 {
		return 20
	}
	return limit
}

func TestPackagesListReadsPackagesFromEmbeddedOfferings(t *testing.T) {
	const offerings = 1001
	const bigOffering = 5 // more packages than fit in the embedded page
	var log requestLog
	kids := func(o int) int {
		if o == bigOffering {
			return 12
		}
		return 2
	}
	ofrID := func(i int) string { return fmt.Sprintf("ofr_%d", i) }
	pkgID := func(o int) func(int) string {
		return func(k int) string { return fmt.Sprintf("pkg_%d_%d", o, k) }
	}
	pkg := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"lookup_key":%q,"position":%d}`, id, id, cursorIndex(id))
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(r.URL.Path)
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		parts := strings.Split(r.URL.Path, "/")
		switch {
		case r.URL.Path == "/projects/proj/offerings":
			if q.Get("expand") != "items.package" {
				t.Errorf("offerings expand = %q, want items.package", q.Get("expand"))
			}
			fmt.Fprint(w, listJSON(r.URL.Path, q.Get("starting_after"), pageLimit(r), offerings, ofrID, func(id string) string {
				o := cursorIndex(id)
				nested := listJSON("/projects/proj/offerings/"+id+"/packages", "", nestedPageSize, kids(o), pkgID(o), pkg)
				return fmt.Sprintf(`{"id":%q,"lookup_key":%q,"packages":%s}`, id, id, nested)
			}))
		case len(parts) == 6 && parts[3] == "offerings" && parts[5] == "packages":
			o := cursorIndex(parts[4])
			fmt.Fprint(w, listJSON(r.URL.Path, q.Get("starting_after"), pageLimit(r), kids(o), pkgID(o), pkg))
		default:
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	out, _, err := runProjectSetupCommand(t, srv.URL, "packages", "list", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data struct {
			Items []struct {
				ID       string `json:"id"`
				Position int    `json:"position"`
			} `json:"items"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if want := (offerings-1)*2 + 12; len(env.Data.Items) != want {
		t.Errorf("packages = %d, want %d", len(env.Data.Items), want)
	}
	for _, item := range env.Data.Items {
		if want := cursorIndex(item.ID); item.Position != want {
			t.Errorf("%s position = %d, want %d", item.ID, item.Position, want)
		}
	}
	// 11 pages of offerings + one request for the big offering's remaining packages.
	if got := len(log.paths); got != 12 {
		t.Errorf("requests = %d, want 12: offerings pages=%d, packages=%d", got, log.count("/projects/proj/offerings"), log.count("/projects/proj/offerings/*/packages"))
	}
	if got := log.count("/projects/proj/offerings/*/packages"); got != 1 {
		t.Errorf("per-offering package requests = %d, want 1 (only the offering with more than %d packages)", got, nestedPageSize)
	}
}

func TestOfferingsVerifyReadsProductsFromEmbeddedLists(t *testing.T) {
	const packages = 250
	const bigPackage = 3 // more products than fit in the embedded page
	var log requestLog
	pkgID := func(i int) string { return fmt.Sprintf("pkg_%d", i) }
	prodID := func(parent string) func(int) string {
		return func(k int) string { return fmt.Sprintf("prod_%s_%d", parent, k) }
	}
	product := func(id string) string {
		return fmt.Sprintf(`{"id":%q,"app_id":"app","store_identifier":%q}`, id, id)
	}
	association := func(id string) string {
		return fmt.Sprintf(`{"eligibility_criteria":"all","product":%s}`, product(id))
	}
	kids := func(p int) int {
		if p == bigPackage {
			return 12
		}
		return 1
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.add(r.URL.Path)
		q := r.URL.Query()
		w.Header().Set("Content-Type", "application/json")
		parts := strings.Split(r.URL.Path, "/")
		switch {
		case r.URL.Path == "/projects/proj/offerings/ofr_1":
			fmt.Fprint(w, `{"id":"ofr_1","lookup_key":"default"}`)
		case r.URL.Path == "/projects/proj/offerings/ofr_1/packages":
			if q.Get("expand") != "items.product" {
				t.Errorf("packages expand = %q, want items.product", q.Get("expand"))
			}
			fmt.Fprint(w, listJSON(r.URL.Path, q.Get("starting_after"), pageLimit(r), packages, pkgID, func(id string) string {
				p := cursorIndex(id)
				nested := listJSON("/projects/proj/packages/"+id+"/products", "", nestedPageSize, kids(p), prodID(id), association)
				return fmt.Sprintf(`{"id":%q,"lookup_key":%q,"products":%s}`, id, id, nested)
			}))
		case r.URL.Path == "/projects/proj/paywalls":
			fmt.Fprint(w, `{"object":"list","items":[]}`)
		case r.URL.Path == "/projects/proj/entitlements":
			if q.Get("expand") != "items.product" {
				t.Errorf("entitlements expand = %q, want items.product", q.Get("expand"))
			}
			// ent_1 holds the same 12 products as the big package.
			nested := listJSON("/projects/proj/entitlements/ent_1/products", "", nestedPageSize, 12, prodID("pkg_3"), product)
			fmt.Fprintf(w, `{"object":"list","items":[{"id":"ent_1","lookup_key":"pro","products":%s}]}`, nested)
		case len(parts) == 6 && parts[3] == "packages" && parts[5] == "products":
			fmt.Fprint(w, listJSON(r.URL.Path, q.Get("starting_after"), pageLimit(r), kids(cursorIndex(parts[4])), prodID(parts[4]), association))
		case len(parts) == 6 && parts[3] == "entitlements" && parts[5] == "products":
			fmt.Fprint(w, listJSON(r.URL.Path, q.Get("starting_after"), pageLimit(r), 12, prodID("pkg_3"), product))
		case len(parts) == 6 && parts[3] == "products" && parts[5] == "prices":
			fmt.Fprint(w, `[]`)
		default:
			http.Error(w, "unexpected request: "+r.URL.Path, http.StatusNotFound)
		}
	}))
	t.Cleanup(srv.Close)

	out, _, err := runProjectSetupCommand(t, srv.URL, "offerings", "verify", "ofr_1", "--json", "--no-input")
	if err != nil {
		t.Fatal(err)
	}
	var env struct {
		Data struct {
			Packages []struct {
				Package  map[string]any `json:"package"`
				Products []any          `json:"products"`
			} `json:"packages"`
			Entitlements []struct {
				Entitlement map[string]any `json:"entitlement"`
				Products    []any          `json:"products"`
			} `json:"entitlements"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &env); err != nil {
		t.Fatal(err)
	}
	if len(env.Data.Packages) != packages || len(env.Data.Packages[bigPackage-1].Products) != 12 {
		t.Errorf("packages = %d, big package products = %d", len(env.Data.Packages), len(env.Data.Packages[bigPackage-1].Products))
	}
	if _, nested := env.Data.Packages[0].Package["products"]; nested {
		t.Error("package output nests products; they belong under the entry's products")
	}
	if len(env.Data.Entitlements) != 1 || len(env.Data.Entitlements[0].Products) != 12 {
		t.Errorf("entitlements = %+v", env.Data.Entitlements)
	}
	if _, nested := env.Data.Entitlements[0].Entitlement["products"]; nested {
		t.Error("entitlement output nests products; they belong under the entry's products")
	}
	// Reads other than prices: offering, 3 package pages, 1 big-package products page, paywalls, entitlements, 1 entitlement products page.
	reads := len(log.paths) - log.count("/projects/proj/products/*/prices")
	if reads != 8 {
		t.Errorf("non-price requests = %d, want 8: %v", reads, log.paths)
	}
	if got := log.count("/projects/proj/packages/*/products"); got != 1 {
		t.Errorf("per-package product requests = %d, want 1 (only the package with more than %d products)", got, nestedPageSize)
	}
}
