package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
)

func TestChartAnnotationWrites(t *testing.T) {
	for _, tc := range []struct {
		action, method, path string
		flags                []string
		want                 map[string]string
	}{
		{"create", "POST", "", []string{"--description", "Launch", "--start-date", "2026-01-01", "--end-date", "2026-01-07"}, map[string]string{"description": "Launch", "start_date": "2026-01-01", "end_date": "2026-01-07"}},
		{"update", "POST", "/ann_x", []string{"ann_x", "--description", "Release", "--start-date", "2026-01-02"}, map[string]string{"description": "Release", "start_date": "2026-01-02"}},
		{"delete", "DELETE", "/ann_x", []string{"ann_x", "--yes"}, nil},
	} {
		t.Run(tc.action, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method != tc.method || r.URL.Path != "/projects/proj/annotations"+tc.path {
					t.Errorf("request = %s %s", r.Method, r.URL)
				}
				if tc.want != nil {
					var body map[string]string
					if err := json.NewDecoder(r.Body).Decode(&body); err != nil || !reflect.DeepEqual(body, tc.want) {
						t.Errorf("body = %v, err = %v, want %v", body, err, tc.want)
					}
				}
				_, _ = io.WriteString(w, `{"id":"ann_x"}`)
			}))
			defer srv.Close()
			args := append([]string{"charts", "annotations", tc.action, "--no-input", "--json"}, tc.flags...)
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			if err != nil || !strings.Contains(out, `"ann_x"`) {
				t.Fatalf("%s: %v", out, err)
			}
		})
	}
}

func TestChartAnnotationValidation(t *testing.T) {
	for _, tc := range []struct{ start, end, description, want string }{
		{"2026-02-29", "2026-03-01", "Launch", "--start-date"},
		{"2026-03-01", "2026-02-01", "Launch", "--end-date"},
		{"2026-03-01", "", "Launch", "--end-date"},
		{"2026-03-01", "2026-03-02", " ", "--start-date and --description are required"},
		{"2026-03-01", "2026-03-02", "", "--start-date and --description are required"},
	} {
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "charts", "annotations", "update", "ann_x", "--start-date", tc.start, "--end-date", tc.end, "--description", tc.description)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%+v: %v", tc, err)
		}
	}
}
